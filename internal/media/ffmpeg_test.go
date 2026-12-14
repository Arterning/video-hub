package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go-quick/internal/model"
)

func TestProcessingReportsPlaybackCoverAndFrames(t *testing.T) {
	for _, binary := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skipf("%s is required for the processing progress test", binary)
		}
	}
	t.Setenv("VIDEO_HUB_FFMPEG", "")
	t.Setenv("VIDEO_HUB_FFPROBE", "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	library := Library{root: t.TempDir()}
	video := model.Video{ID: "progress"}
	dir := library.Directory(video.ID)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	output, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i",
		"testsrc2=size=160x90:rate=2", "-t", "200", "-c:v", "mpeg4", "-f", "avi", filepath.Join(dir, SourceFile)).CombinedOutput()
	if err != nil {
		t.Fatalf("generate fixture: %v: %s", err, output)
	}
	var stages []string
	var screenshots []int
	playbackProgress := 0
	if err := library.process(ctx, &video, func(update ProcessingProgress) {
		if len(stages) == 0 || stages[len(stages)-1] != update.Stage {
			stages = append(stages, update.Stage)
		}
		switch update.Stage {
		case "transcode":
			if update.Total != 100 || update.Completed < playbackProgress || update.Completed >= 100 {
				t.Errorf("unexpected transcode progress: %+v", update)
			}
			playbackProgress = update.Completed
		case "frames":
			if update.Total != 4 {
				t.Errorf("expected four minute screenshots, got %+v", update)
			}
			screenshots = append(screenshots, update.Completed)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stages, []string{"transcode", "cover", "frames"}) || playbackProgress == 0 ||
		!slices.Equal(screenshots, []int{0, 1, 2, 3, 4}) || video.FrameCount != 4 {
		t.Fatalf("unexpected processing progress: stages=%v, transcode=%d, screenshots=%v, final count=%d",
			stages, playbackProgress, screenshots, video.FrameCount)
	}
}
