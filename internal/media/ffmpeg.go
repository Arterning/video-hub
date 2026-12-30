package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"go-quick/internal/model"
)

const (
	SourceFile   = "source"
	PlaybackFile = "playback.mp4"
	CoverFile    = "cover.jpg"
	videoFormats = "mov,matroska,webm,avi,mpegts,mpeg,flv,asf,ogg,mp3,wav,flac,aac"
)

func FrameFile(second int) string {
	return fmt.Sprintf("frame-%d.jpg", second)
}

type probeData struct {
	Streams []struct {
		Type     string `json:"codec_type"`
		Codec    string `json:"codec_name"`
		Pixel    string `json:"pix_fmt"`
		Duration string `json:"duration"`
		Width    int    `json:"width"`
		Height   int    `json:"height"`
		SideData []struct {
			Rotation float64 `json:"rotation"`
		} `json:"side_data_list"`
		Disposition struct {
			AttachedPicture int `json:"attached_pic"`
			TimedThumbnails int `json:"timed_thumbnails"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
		Tags     struct {
			MajorBrand string `json:"major_brand"`
		} `json:"tags"`
	} `json:"format"`
}

func (info probeData) sourceContentType(originalName string) string {
	format, _, _ := strings.Cut(info.Format.Name, ",")
	switch format {
	case "mov":
		if strings.TrimSpace(info.Format.Tags.MajorBrand) == "qt" {
			return "video/quicktime"
		}
		return "video/mp4"
	case "matroska", "webm":
		if format == "webm" || strings.EqualFold(filepath.Ext(originalName), ".webm") {
			return "video/webm"
		}
		return "video/x-matroska"
	case "avi":
		return "video/x-msvideo"
	case "mpegts":
		return "video/mp2t"
	case "mpeg":
		return "video/mpeg"
	case "flv":
		return "video/x-flv"
	case "asf":
		return "video/x-ms-asf"
	case "ogg":
		return "video/ogg"
	default:
		return "application/octet-stream"
	}
}

func (l *Library) process(ctx context.Context, video *model.Video, report func(ProcessingProgress)) error {
	dir := l.Directory(video.ID)
	source := filepath.Join(dir, SourceFile)
	playback := filepath.Join(dir, PlaybackFile)
	info, err := probe(ctx, source)
	if err != nil {
		return err
	}
	if video.Transcode != nil && !*video.Transcode {
		video.SourceContentType = info.sourceContentType(video.OriginalName)
		return buildPreviews(ctx, video, source, source, dir, info, report)
	}
	canCopy, hasVideo, hasAudio := false, false, false
	copyAudio := true
	duration := parseDuration(info.Format.Duration)
	for _, stream := range info.Streams {
		if stream.Type == "video" && stream.Disposition.AttachedPicture == 0 && stream.Disposition.TimedThumbnails == 0 && !hasVideo {
			hasVideo = true
			canCopy = stream.Codec == "h264" && stream.Pixel == "yuv420p"
			if duration == 0 {
				duration = parseDuration(stream.Duration)
			}
		}
		if stream.Type == "audio" && !hasAudio {
			hasAudio = true
			copyAudio = stream.Codec == "aac"
		}
	}
	if !hasVideo {
		return fmt.Errorf("source contains no video")
	}
	args := []string{"-i", source, "-map", "0:V:0", "-map", "0:a:0?", "-map_metadata", "-1"}
	prepared := false
	if video.Transcode == nil && canCopy && copyAudio {
		err = preparePlayback(ctx, "remux", duration, report, append(args, "-c", "copy", "-movflags", "+faststart", playback)...)
		prepared = err == nil
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if !prepared {
		err = preparePlayback(ctx, "transcode", duration, report, append(args, "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2",
			"-c:v", "libx264", "-preset", "veryfast", "-crf", "22", "-pix_fmt", "yuv420p",
			"-c:a", "aac", "-movflags", "+faststart", playback)...)
		if err != nil {
			return err
		}
	}
	info, err = probe(ctx, playback)
	if err != nil {
		return err
	}
	return buildPreviews(ctx, video, source, playback, dir, info, report)
}

func buildPreviews(ctx context.Context, video *model.Video, source, playback, dir string, info probeData, report func(ProcessingProgress)) error {
	report(ProcessingProgress{Stage: "cover"})
	for _, stream := range info.Streams {
		if stream.Type == "video" && stream.Disposition.AttachedPicture == 0 && stream.Disposition.TimedThumbnails == 0 {
			video.Width, video.Height = stream.Width, stream.Height
			video.Duration = parseDuration(stream.Duration)
			break
		}
	}
	if video.Duration == 0 {
		video.Duration = parseDuration(info.Format.Duration)
	}
	if video.Duration == 0 || video.Width == 0 || video.Height == 0 {
		return fmt.Errorf("could not determine playback video metadata")
	}
	if err := capture(ctx, playback, filepath.Join(dir, CoverFile), video.Duration/10, 640); err != nil {
		return err
	}
	if video.FrameMode == model.FrameModeKeyframes {
		count, err := captureKeyframes(ctx, source, dir, report)
		video.FrameCount = count
		return err
	}
	video.FrameCount = 0
	interval := video.ScreenshotInterval()
	progress := ProcessingProgress{Stage: "frames", Total: int(math.Ceil(video.Duration / float64(interval)))}
	report(progress)
	for second := 0; float64(second) < video.Duration; second += interval {
		if err := capture(ctx, playback, filepath.Join(dir, FrameFile(second)), float64(second), 960); err != nil {
			return err
		}
		video.FrameCount++
		progress.Completed = video.FrameCount
		report(progress)
	}
	return nil
}

func capture(ctx context.Context, playback, output string, second float64, width int) error {
	if err := os.Remove(output); err != nil && !os.IsNotExist(err) {
		return err
	}
	captureAt := func(at float64) error {
		if err := ffmpeg(ctx, "-ss", strconv.FormatFloat(at, 'f', 6, 64), "-i", playback,
			"-map", "0:V:0", "-frames:v", "1", "-vf", fmt.Sprintf("scale='min(iw,%d)':-2", width),
			"-q:v", "4", "-update", "1", output); err != nil {
			return err
		}
		_, err := os.Stat(output)
		return err
	}
	err := captureAt(second)
	if os.IsNotExist(err) && second > 0 {
		// A final frame can span the requested timestamp without a later frame to seek to.
		err = captureAt(math.Max(0, second-1))
	}
	return err
}

func parseDuration(value string) float64 {
	duration, err := strconv.ParseFloat(value, 64)
	if err != nil || duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return 0
	}
	return duration
}

func probe(ctx context.Context, source string) (probeData, error) {
	var info probeData
	output, err := run(ctx, "VIDEO_HUB_FFPROBE", "ffprobe", "-v", "error",
		"-protocol_whitelist", "file", "-format_whitelist", videoFormats,
		"-show_streams", "-show_format", "-of", "json", source)
	if err != nil {
		return info, err
	}
	return info, json.Unmarshal(output, &info)
}

func ffmpeg(ctx context.Context, args ...string) error {
	cmd := ffmpegCommand(ctx, args...)
	_, err := commandOutput(cmd)
	return err
}

func preparePlayback(ctx context.Context, stage string, duration float64, report func(ProcessingProgress), args ...string) error {
	progress := ProcessingProgress{Stage: stage}
	if duration <= 0 {
		report(progress)
		return ffmpeg(ctx, args...)
	}
	progress.Total = 100
	report(progress)
	cmd := ffmpegCommand(ctx, append([]string{"-progress", "pipe:1", "-stats_period", "0.5", "-nostats"}, args...)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr ffmpegLog
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		value, ok := strings.CutPrefix(scanner.Text(), "out_time_us=")
		if !ok {
			continue
		}
		microseconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil || microseconds <= 0 {
			continue
		}
		// FFmpeg can still be finalizing the file after it processes the last frame.
		percent := int(min(99, float64(microseconds)/1_000_000/duration*100))
		if percent > progress.Completed {
			progress.Completed = percent
			report(progress)
		}
	}
	if err := scanner.Err(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%s: %w: %s", cmd.Path, err, stderr.buffer.String())
	}
	return nil
}

type ffmpegLog struct {
	buffer bytes.Buffer
}

func (log *ffmpegLog) Write(data []byte) (int, error) {
	const limit = 8 << 10
	_, _ = log.buffer.Write(data[:min(limit-log.buffer.Len(), len(data))])
	return len(data), nil
}

func ffmpegCommand(ctx context.Context, args ...string) *exec.Cmd {
	return mediaCommand(ctx, "VIDEO_HUB_FFMPEG", "ffmpeg",
		append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
			"-protocol_whitelist", "file", "-format_whitelist", videoFormats}, args...)...)
}

func run(ctx context.Context, variable, binary string, args ...string) ([]byte, error) {
	return commandOutput(mediaCommand(ctx, variable, binary, args...))
}

func mediaCommand(ctx context.Context, variable, binary string, args ...string) *exec.Cmd {
	if configured := os.Getenv(variable); configured != "" {
		binary = configured
	}
	return exec.CommandContext(ctx, binary, args...)
}

func commandOutput(cmd *exec.Cmd) ([]byte, error) {
	output, err := cmd.Output()
	if processError, ok := err.(*exec.ExitError); ok {
		return nil, fmt.Errorf("%s: %w: %s", cmd.Path, err, processError.Stderr)
	}
	return output, err
}
