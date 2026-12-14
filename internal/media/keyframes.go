package media

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	KeyframeManifest = "keyframes.json"
	keyframePattern  = "keyframe-%d.jpg"
)

func KeyframeFile(index int) string {
	return fmt.Sprintf(keyframePattern, index)
}

func captureKeyframes(ctx context.Context, source, dir string, report func(ProcessingProgress)) (int, error) {
	progress := ProcessingProgress{Stage: "keyframes"}
	report(progress)
	// The muxer emits one timestamp record per numbered JPEG, in the same order.
	cmd := ffmpegCommand(ctx, "-skip_frame", "nokey", "-i", source, "-map", "0:V:0",
		"-vf", "select=key,scale='min(iw,960)':-2", "-fps_mode", "passthrough", "-enc_time_base", "filter",
		"-q:v", "4", "-stats_mux_pre", "pipe:1", "-stats_mux_pre_fmt", "{pts} {tb}",
		"-start_number", "0", keyframePattern)
	cmd.Dir = dir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	var stderr ffmpegLog
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	var timestamps []float64
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		var pts, numerator, denominator int64
		if _, err := fmt.Sscanf(scanner.Text(), "%d %d/%d", &pts, &numerator, &denominator); err != nil ||
			numerator <= 0 || denominator <= 0 {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return 0, fmt.Errorf("invalid keyframe timestamp %q", scanner.Text())
		}
		timestamps = append(timestamps, max(0, float64(pts)*float64(numerator)/float64(denominator)))
		progress.Completed = len(timestamps)
		report(progress)
	}
	if err := scanner.Err(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return 0, err
	}
	if err := cmd.Wait(); err != nil {
		return 0, fmt.Errorf("%s: %w: %s", cmd.Path, err, stderr.buffer.String())
	}
	if len(timestamps) == 0 {
		return 0, fmt.Errorf("no keyframes were extracted")
	}
	data, err := json.Marshal(timestamps)
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(dir, KeyframeManifest), data, 0o600); err != nil {
		return 0, err
	}
	return len(timestamps), nil
}
