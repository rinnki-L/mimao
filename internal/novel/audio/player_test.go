package audio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/audio"
)

// These tests use ffmpeg (lavfi) to synthesise media locally; they skip when
// ffmpeg is unavailable.

func makeSineWav(t *testing.T, dir string) string {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	out := filepath.Join(dir, "sine.wav")
	cmd := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-ar", "44100", "-ac", "1", out)
	if err := cmd.Run(); err != nil {
		t.Skipf("ffmpeg lavfi unavailable: %v", err)
	}
	return out
}

func TestTranscodeToMP3Decodable(t *testing.T) {
	dir := t.TempDir()
	wav := makeSineWav(t, dir)
	mp3 := filepath.Join(dir, "out.mp3")
	if err := transcodeToMP3(context.Background(), wav, mp3); err != nil {
		t.Fatalf("transcode: %v", err)
	}
	f, err := os.Open(mp3)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ap, err := audio.OpenStream(f)
	if err != nil {
		t.Fatalf("decode transcoded mp3: %v", err)
	}
	defer ap.Close()
	if ap.Duration() <= 0 {
		t.Fatalf("zero duration")
	}
}

func TestOpenAudioFilePassesThroughDecodable(t *testing.T) {
	dir := t.TempDir()
	wav := makeSineWav(t, dir)
	mp3 := filepath.Join(dir, "ok.mp3")
	if err := transcodeToMP3(context.Background(), wav, mp3); err != nil {
		t.Skipf("transcode helper unavailable: %v", err)
	}
	f, err := os.Open(mp3)
	if err != nil {
		t.Fatal(err)
	}
	ap, used, err := openAudioFile(context.Background(), f)
	if err != nil {
		t.Fatalf("openAudioFile: %v", err)
	}
	defer ap.Close()
	defer used.Close()
	if used.Name() != mp3 {
		t.Fatalf("expected pass-through file %q, got %q", mp3, used.Name())
	}
}

func TestOpenAudioFileGarbageErrors(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "junk.bin")
	if err := os.WriteFile(p, []byte("not audio at all, just bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, _, err = openAudioFile(context.Background(), f)
	if err == nil {
		t.Fatalf("expected decode error for garbage input")
	}
}
