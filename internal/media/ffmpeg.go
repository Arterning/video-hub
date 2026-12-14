package media

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"go-quick/internal/model"
)

const (
	SourceFile   = "source"
	PlaybackFile = "playback.mp4"
	CoverFile    = "cover.jpg"
	videoFormats = "mov,matroska,webm,avi,mpegts,mpeg,flv,asf,ogg"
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
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func (l *Library) process(ctx context.Context, video *model.Video) error {
	dir := l.Directory(video.ID)
	source := filepath.Join(dir, SourceFile)
	playback := filepath.Join(dir, PlaybackFile)
	info, err := probe(ctx, source)
	if err != nil {
		return err
	}
	canCopy, hasVideo, hasAudio := false, false, false
	copyAudio := true
	for _, stream := range info.Streams {
		if stream.Type == "video" && !hasVideo {
			hasVideo = true
			canCopy = stream.Codec == "h264" && stream.Pixel == "yuv420p"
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
	if canCopy && copyAudio {
		err = ffmpeg(ctx, append(args, "-c", "copy", "-movflags", "+faststart", playback)...)
		if err == nil {
			return buildPreviews(ctx, video, playback, dir)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	err = ffmpeg(ctx, append(args, "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "22", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-movflags", "+faststart", playback)...)
	if err != nil {
		return err
	}
	return buildPreviews(ctx, video, playback, dir)
}

func buildPreviews(ctx context.Context, video *model.Video, playback, dir string) error {
	info, err := probe(ctx, playback)
	if err != nil {
		return err
	}
	for _, stream := range info.Streams {
		if stream.Type == "video" {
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
	video.FrameCount = 0
	for second := 0; float64(second) < video.Duration; second += FrameInterval {
		if err := capture(ctx, playback, filepath.Join(dir, FrameFile(second)), float64(second), 960); err != nil {
			return err
		}
		video.FrameCount++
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
	_, err := run(ctx, "VIDEO_HUB_FFMPEG", "ffmpeg",
		append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
			"-protocol_whitelist", "file", "-format_whitelist", videoFormats}, args...)...)
	return err
}

func run(ctx context.Context, variable, binary string, args ...string) ([]byte, error) {
	if configured := os.Getenv(variable); configured != "" {
		binary = configured
	}
	output, err := exec.CommandContext(ctx, binary, args...).Output()
	if processError, ok := err.(*exec.ExitError); ok {
		return nil, fmt.Errorf("%s: %w: %s", binary, err, processError.Stderr)
	}
	return output, err
}
