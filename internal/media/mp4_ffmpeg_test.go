//go:build ffmpeg

package media

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"am-tagger/internal/config"
)

type ffprobeReport struct {
	Streams []struct {
		CodecType   string `json:"codec_type"`
		CodecName   string `json:"codec_name"`
		SampleRate  string `json:"sample_rate"`
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		FormatName string            `json:"format_name"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
}

func requireFFmpeg(t *testing.T) (ffmpegBin, ffprobeBin string) {
	t.Helper()
	var err error
	if ffmpegBin, err = exec.LookPath("ffmpeg"); err != nil {
		t.Fatalf("ffmpeg not found in PATH: %v", err)
	}
	if ffprobeBin, err = exec.LookPath("ffprobe"); err != nil {
		t.Fatalf("ffprobe not found in PATH: %v", err)
	}
	return ffmpegBin, ffprobeBin
}

func ffmpegAudioMD5(t *testing.T, ffmpegBin, path string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-nostdin", "-hide_banner", "-v", "error", "-xerror",
		"-i", path, "-map", "0:a", "-f", "md5", "-",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("ffmpeg validation failed for %s: %v\nstderr: %s", path, err, stderr.String())
	}
	if stderr.Len() > 0 {
		t.Fatalf("ffmpeg reported errors for %s:\n%s", path, stderr.String())
	}
	md5 := strings.TrimSpace(stdout.String())
	if !strings.HasPrefix(md5, "MD5=") {
		t.Fatalf("unexpected ffmpeg md5 output for %s: %q", path, md5)
	}
	return md5
}

func ffprobeInspect(t *testing.T, ffprobeBin, path string) ffprobeReport {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, ffprobeBin,
		"-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", path,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("ffprobe failed for %s: %v\nstderr: %s", path, err, stderr.String())
	}
	var rep ffprobeReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("ffprobe json decode failed: %v", err)
	}
	return rep
}

func lowerTags(raw map[string]string) map[string]string {
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		out[strings.ToLower(k)] = v
	}
	return out
}

func hasAttachedCover(rep ffprobeReport, codec string) bool {
	for _, s := range rep.Streams {
		if s.Disposition.AttachedPic == 1 && s.CodecName == codec {
			return true
		}
	}
	return false
}

func TestM4AFFmpegIntegrity(t *testing.T) {
	ffmpegBin, ffprobeBin := requireFFmpeg(t)
	origRaw, err := os.ReadFile("../../testdata/silence.m4a")
	must(t, err)

	var cover bytes.Buffer
	must(t, jpeg.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil))

	layouts := []struct {
		name           string
		customLayout   bool
		stripUdta      bool
		mdatBeforeMoov bool
	}{
		{name: "default"},
		{name: "bare-faststart", customLayout: true, stripUdta: true, mdatBeforeMoov: false},
	}

	for _, tc := range layouts {
		t.Run(tc.name, func(t *testing.T) {
			b := sample(t, tc.name+".m4a")
			p := b.Files[0].Path
			if tc.customLayout {
				must(t, os.WriteFile(p, buildMP4LayoutForTest(t, origRaw, tc.stripUdta, tc.mdatBeforeMoov), 0o644))
				var err error
				b.Files, err = Scan([]string{p})
				must(t, err)
			}

			beforeMD5 := ffmpegAudioMD5(t, ffmpegBin, p)
			beforeProbe := ffprobeInspect(t, ffprobeBin, p)
			if len(beforeProbe.Streams) == 0 || beforeProbe.Streams[0].CodecType != "audio" {
				t.Fatalf("unexpected source streams: %+v", beforeProbe.Streams)
			}
			origCodec := beforeProbe.Streams[0].CodecName
			origRate := beforeProbe.Streams[0].SampleRate

			// 1) Full write with embedded JPEG cover.
			b.Cover = cover.Bytes()
			must(t, b.Write(t.Context(), nil).Items[0].Err)

			if afterMD5 := ffmpegAudioMD5(t, ffmpegBin, p); afterMD5 != beforeMD5 {
				t.Fatalf("decoded audio MD5 changed after full write: before=%s after=%s", beforeMD5, afterMD5)
			}
			rep := ffprobeInspect(t, ffprobeBin, p)
			if len(rep.Streams) == 0 || rep.Streams[0].CodecName != origCodec || rep.Streams[0].SampleRate != origRate {
				t.Fatalf("audio stream attributes changed: before=(%s,%s) after=%+v", origCodec, origRate, rep.Streams)
			}
			if !hasAttachedCover(rep, "mjpeg") {
				t.Fatalf("expected attached mjpeg cover stream, got %+v", rep.Streams)
			}
			tags := lowerTags(rep.Format.Tags)
			for k, want := range map[string]string{
				"title":        "春",
				"artist":       "A, B",
				"album":        "专辑",
				"album_artist": "A, B",
				"composer":     "C, D",
				"genre":        "Pop",
				"date":         "2026-03-01",
				"track":        "1/1",
				"disc":         "1/1",
				"copyright":    "2026",
			} {
				if tags[k] != want {
					t.Errorf("ffprobe tag %q = %q, want %q (all=%+v)", k, tags[k], want, tags)
				}
			}

			// 2) Incremental write preserves audio MD5, existing tags, and cover.
			var err error
			b.Files, err = Scan([]string{p})
			must(t, err)
			b.Options.Clear = false
			b.Options.Fields = map[string]bool{config.FieldTitle: true}
			b.Album.Tracks[0].Title = "夏"
			must(t, b.Write(t.Context(), nil).Items[0].Err)

			if incMD5 := ffmpegAudioMD5(t, ffmpegBin, p); incMD5 != beforeMD5 {
				t.Fatalf("decoded audio MD5 changed after incremental write: before=%s after=%s", beforeMD5, incMD5)
			}
			incRep := ffprobeInspect(t, ffprobeBin, p)
			incTags := lowerTags(incRep.Format.Tags)
			if incTags["title"] != "夏" || incTags["artist"] != "A, B" || !hasAttachedCover(incRep, "mjpeg") {
				t.Fatalf("incremental write broke tags or cover: tags=%+v streams=%+v", incTags, incRep.Streams)
			}

			// 3) Clear mode preserves audio MD5 and removes cover stream.
			b.Files, err = Scan([]string{p})
			must(t, err)
			b.Options.Clear = true
			b.Options.Fields = map[string]bool{}
			b.Cover = nil
			must(t, b.Write(t.Context(), nil).Items[0].Err)

			if clearMD5 := ffmpegAudioMD5(t, ffmpegBin, p); clearMD5 != beforeMD5 {
				t.Fatalf("decoded audio MD5 changed after clear: before=%s after=%s", beforeMD5, clearMD5)
			}
			clearRep := ffprobeInspect(t, ffprobeBin, p)
			if hasAttachedCover(clearRep, "mjpeg") {
				t.Fatalf("expected attached cover removed after clear: %+v", clearRep.Streams)
			}
		})
	}
}
