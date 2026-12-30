package media

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go-quick/internal/model"
)

func seconds(ms int64) string {
	return fmt.Sprintf("%d.%03d", ms/1000, ms%1000)
}

func (l *Library) render(ctx context.Context, task model.EditTask, report func(ProcessingProgress)) error {
	var assets []model.Asset
	if err := l.db.WithContext(ctx).Where("project_id = ?", task.ProjectID).Find(&assets).Error; err != nil {
		return err
	}
	sources := make(map[string]model.Asset, len(assets))
	for _, asset := range assets {
		sources[asset.ID] = asset
	}
	timeline := task.Timeline
	if len(timeline.Video) == 0 {
		return fmt.Errorf("empty timeline")
	}
	width, height := 1920, 1080
	first := sources[timeline.Video[0].AssetID]
	if first.Height > first.Width {
		width, height = height, width
	}

	var graph []string
	var inputs []string
	var concat, mix strings.Builder
	var inputCount int
	addInput := func(clip model.Clip, lead int64) int {
		inputs = append(inputs, "-ss", seconds(clip.In-lead), "-t", seconds(clip.Out-clip.In+lead+100),
			"-i", l.AssetSource(sources[clip.AssetID]))
		inputCount++
		return inputCount - 1
	}
	for index, clip := range timeline.Video {
		asset := sources[clip.AssetID]
		// Decode a short lead-in so a cut between two frames has a picture even at low frame rates.
		lead := min(clip.In, 1000)
		input := addInput(clip, lead)
		duration := seconds(clip.Out - clip.In)
		graph = append(graph, fmt.Sprintf(
			"[%d:V:0]setpts=PTS-STARTPTS,fps=30,tpad=stop_mode=clone:stop_duration=1,trim=start=%s:duration=%s,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p[v%d]",
			input, seconds(lead), duration, width, height, width, height, index))
		audio := "anullsrc=r=48000:cl=stereo"
		if asset.HasAudio && clip.Volume > 0 {
			audio = fmt.Sprintf("[%d:a:0]aresample=48000:async=1:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo,atrim=start=%s,asetpts=PTS-STARTPTS,volume=%f,apad", input, seconds(lead), clip.Volume)
		}
		graph = append(graph, fmt.Sprintf("%s,atrim=duration=%s,asetpts=PTS-STARTPTS[a%d]", audio, duration, index))
		fmt.Fprintf(&concat, "[v%d][a%d]", index, index)
	}
	graph = append(graph, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[video][original]", concat.String(), len(timeline.Video)))
	mix.WriteString("[original]")
	total := timeline.Duration()
	mixed := 1
	for i, clip := range timeline.Audio {
		if clip.Start >= total {
			break
		}
		clip.Out = min(clip.Out, clip.In+total-clip.Start)
		input := addInput(clip, 0)
		graph = append(graph, fmt.Sprintf("[%d:a:0]aresample=48000:async=1:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo,atrim=duration=%s,asetpts=PTS-STARTPTS,volume=%f,adelay=%d:all=1[extra%d]",
			input, seconds(clip.Out-clip.In), clip.Volume, clip.Start, i))
		fmt.Fprintf(&mix, "[extra%d]", i)
		mixed++
	}
	graph = append(graph, fmt.Sprintf("%samix=inputs=%d:duration=first:normalize=0,alimiter=limit=0.97:latency=1[audio]", mix.String(), mixed))
	script := filepath.Join(l.ProjectDir(task.ProjectID), task.ID+".filter")
	if err := os.WriteFile(script, []byte(strings.Join(graph, ";")), 0600); err != nil {
		return err
	}
	defer os.Remove(script)
	output := l.OutputFile(task)
	args := append(inputs, "-filter_complex_threads", "2", "-/filter_complex", script, "-map", "[video]", "-map", "[audio]",
		"-t", seconds(total), "-c:v", "libx264", "-preset", "veryfast", "-crf", "22", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", output)
	if err := preparePlayback(ctx, "export", float64(total)/1000, report, args...); err != nil {
		return err
	}
	info, err := probe(ctx, output)
	if err != nil {
		return err
	}
	if len(info.Streams) < 2 || parseDuration(info.Format.Duration) == 0 {
		return fmt.Errorf("incomplete export")
	}
	return nil
}
