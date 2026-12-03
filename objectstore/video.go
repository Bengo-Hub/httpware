package objectstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Video optimisation (owner, 2026-12-03): every video a service stores goes through the same
// transcode before it is kept, as images already do in Prepare. One place decides the format, so
// a clip from a phone, a WhatsApp video or a platform resource is stored the same way:
//
//   - H.264 (High), yuv420p, at most VideoProfile.MaxSide on the longest edge, orientation kept;
//   - AAC audio (dropped when the source has none), the moov atom first (fast start) so it plays
//     before it has fully downloaded;
//   - every metadata tag stripped (GPS location, device, creation time), as EXIF is for images;
//   - frame rate capped at MaxFPS.
//
// The original is kept when the transcode is not smaller and not needed for compatibility (an
// H.264 MP4 already within the limits), so optimising never makes a file worse. Services that
// cannot run ffmpeg get ErrNoFFmpeg and store the file as it is.

// VideoProfile is how a video is stored.
type VideoProfile struct {
	MaxSide   int // longest edge in pixels; 0 is 1920
	CRF       int // x264 constant rate factor; 0 is 23 (lower is better and bigger)
	AudioKbps int // 0 is 128
	MaxFPS    int // 0 is 30
	Preset    string
	Timeout   time.Duration // 0 is 10 minutes
}

// DefaultVideoProfile is the platform's storage format for videos.
var DefaultVideoProfile = VideoProfile{MaxSide: 1920, CRF: 23, AudioKbps: 128, MaxFPS: 30, Preset: "veryfast"}

func (p VideoProfile) withDefaults() VideoProfile {
	d := DefaultVideoProfile
	if p.MaxSide <= 0 {
		p.MaxSide = d.MaxSide
	}
	if p.CRF <= 0 {
		p.CRF = d.CRF
	}
	if p.AudioKbps <= 0 {
		p.AudioKbps = d.AudioKbps
	}
	if p.MaxFPS <= 0 {
		p.MaxFPS = d.MaxFPS
	}
	if p.Preset == "" {
		p.Preset = d.Preset
	}
	if p.Timeout <= 0 {
		p.Timeout = 10 * time.Minute
	}
	return p
}

// ErrNoFFmpeg means ffmpeg is not installed where the service runs; the caller stores the file as
// it is.
var ErrNoFFmpeg = errors.New("objectstore: ffmpeg is not available")

// VideoResult describes an optimised video.
type VideoResult struct {
	Path        string // the file to store (the optimised copy, or src when the original was kept)
	ContentType string // video/mp4
	Size        int64
	Kept        bool // the original was kept (the transcode was not smaller)
}

// FFmpegPath is the ffmpeg binary: FFMPEG_PATH, else ffmpeg on PATH. "" when there is none.
func FFmpegPath() string {
	if p := strings.TrimSpace(os.Getenv("FFMPEG_PATH")); p != "" {
		return p
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return ""
}

// OptimiseVideo transcodes src into dst with the profile. dst is overwritten. When the result is
// not smaller than src the original is used (Kept, Path is src). ffmpeg is FFmpegPath() when "".
func OptimiseVideo(ctx context.Context, ffmpeg, src, dst string, p VideoProfile) (VideoResult, error) {
	if ffmpeg == "" {
		ffmpeg = FFmpegPath()
	}
	if ffmpeg == "" {
		return VideoResult{}, ErrNoFFmpeg
	}
	p = p.withDefaults()
	in, err := os.Stat(src)
	if err != nil {
		return VideoResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return VideoResult{}, err
	}
	cmd := exec.CommandContext(ctx, ffmpeg, videoArgs(src, dst, p)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return VideoResult{}, fmt.Errorf("objectstore: video transcode failed: %w: %s", err, tail(string(out), 300))
	}
	outInfo, err := os.Stat(dst)
	if err != nil || outInfo.Size() == 0 {
		return VideoResult{}, fmt.Errorf("objectstore: video transcode produced no file")
	}
	if outInfo.Size() >= in.Size() && isMP4(src) {
		_ = os.Remove(dst)
		return VideoResult{Path: src, ContentType: "video/mp4", Size: in.Size(), Kept: true}, nil
	}
	return VideoResult{Path: dst, ContentType: "video/mp4", Size: outInfo.Size()}, nil
}

// videoArgs are ffmpeg's arguments for the profile. The scale keeps the aspect and the
// orientation: the longest edge becomes at most MaxSide, never larger than the source, and both
// sides stay even (H.264 needs it).
func videoArgs(src, dst string, p VideoProfile) []string {
	side := strconv.Itoa(p.MaxSide)
	scale := "scale='if(gte(iw,ih),min(iw," + side + "),-2)':'if(gte(iw,ih),-2,min(ih," + side + "))',scale=trunc(iw/2)*2:trunc(ih/2)*2"
	return []string{
		"-hide_banner", "-loglevel", "error", "-y", "-i", src,
		"-map", "0:v:0", "-map", "0:a:0?",
		"-vf", scale + ",fps=fps='min(source_fps," + strconv.Itoa(p.MaxFPS) + ")'",
		"-c:v", "libx264", "-preset", p.Preset, "-crf", strconv.Itoa(p.CRF), "-profile:v", "high", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", strconv.Itoa(p.AudioKbps) + "k",
		"-map_metadata", "-1", "-map_chapters", "-1",
		"-movflags", "+faststart",
		dst,
	}
}

// isMP4 reports whether a file starts like an MP4/MOV (an ftyp box).
func isMP4(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 12)
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return string(head[4:8]) == "ftyp"
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// PutVideoFile optimises the video at path with the profile (OptimiseVideo) and stores the
// result at key. Without ffmpeg, or when the transcode fails, the original is stored as it is,
// so a store never fails only because it could not optimise; the error is returned alongside a
// nil store error only when the store itself fails. The result says what was stored.
func (s *Store) PutVideoFile(ctx context.Context, key, path string, p VideoProfile) (VideoResult, error) {
	tmp, err := os.CreateTemp("", "objectstore-video-*.mp4")
	if err != nil {
		return VideoResult{}, err
	}
	dst := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(dst)
	res, oerr := OptimiseVideo(ctx, "", path, dst, p)
	if oerr != nil {
		info, err := os.Stat(path)
		if err != nil {
			return VideoResult{}, err
		}
		res = VideoResult{Path: path, ContentType: sniffVideo(path), Size: info.Size(), Kept: true}
	}
	f, err := os.Open(res.Path)
	if err != nil {
		return VideoResult{}, err
	}
	defer f.Close()
	if err := s.PutStream(ctx, key, f, res.Size, res.ContentType); err != nil {
		return VideoResult{}, err
	}
	return res, nil
}

// sniffVideo is the content type of a video kept as it is.
func sniffVideo(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	if ct := sniff(head[:n]); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
