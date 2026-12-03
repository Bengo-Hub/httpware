package objectstore

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A large portrait clip with a location tag is stored smaller, at most MaxSide on its long edge,
// still portrait, fast start, with no metadata left.
func TestOptimiseVideo(t *testing.T) {
	ff := FFmpegPath()
	if ff == "" {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "phone.mov")
	mk := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=1080x1920:rate=60:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-crf", "8", "-c:a", "aac",
		"-metadata", "location=+01.2921+036.8219/", "-metadata", "title=secret", src)
	if out, err := mk.CombinedOutput(); err != nil {
		t.Skipf("cannot make a test clip: %v %s", err, out)
	}
	res, err := OptimiseVideo(context.Background(), ff, src, filepath.Join(dir, "out.mp4"), VideoProfile{MaxSide: 960})
	if err != nil {
		t.Fatal(err)
	}
	in, _ := os.Stat(src)
	if res.Kept || res.Size >= in.Size() || res.ContentType != "video/mp4" {
		t.Fatalf("result %+v, source %d bytes", res, in.Size())
	}
	probe := filepath.Join(filepath.Dir(ff), "ffprobe"+filepath.Ext(ff))
	if _, err := os.Stat(probe); err != nil {
		return
	}
	out, err := exec.Command(probe, "-v", "error", "-show_entries", "stream=width,height,r_frame_rate:format_tags",
		"-of", "default=nw=1", res.Path).CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "width=540") || !strings.Contains(s, "height=960") {
		t.Fatalf("not scaled to 960 on the long edge, portrait kept: %s", s)
	}
	if !strings.Contains(s, "r_frame_rate=30/1") {
		t.Fatalf("frame rate not capped at 30: %s", s)
	}
	if strings.Contains(s, "location") || strings.Contains(s, "secret") {
		t.Fatalf("metadata left: %s", s)
	}
}

func TestOptimiseVideoWithoutFFmpeg(t *testing.T) {
	t.Setenv("FFMPEG_PATH", "")
	t.Setenv("PATH", "")
	if _, err := OptimiseVideo(context.Background(), "", "x.mp4", "y.mp4", VideoProfile{}); err != ErrNoFFmpeg {
		t.Fatalf("err = %v", err)
	}
}
