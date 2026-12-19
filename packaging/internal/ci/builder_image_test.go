package ci

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	pinTestOwner  = "edgarcnp"
	pinTestDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

var (
	pinTestOldRef = "ghcr.io/edgarcnp/tapbuild-base:2026.10.01.7@" + pinTestDigest
	pinTestNewRef = "ghcr.io/edgarcnp/tapbuild-base:2026.12.07.108@" + pinTestDigest
)

func writePinsFixture(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pins.json")
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func pinsFixtureContent(ref string) string {
	return "{\n  \"image\": \"" + ref + "\",\n  \"note\": \"keep\"\n}\n"
}

func TestPinBuilderImageRewritesOnlyTheRef(t *testing.T) {
	content := pinsFixtureContent(pinTestOldRef)
	file := writePinsFixture(t, content)
	if err := PinBuilderImage(file, pinTestNewRef, ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(content, pinTestOldRef, pinTestNewRef, 1)
	if string(data) != want {
		t.Errorf("pins file = %q, want %q", data, want)
	}
}

func TestPinBuilderImageLowercasesOwner(t *testing.T) {
	file := writePinsFixture(t, pinsFixtureContent(pinTestOldRef))
	if err := PinBuilderImage(file, pinTestNewRef, "Edgarcnp"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), pinTestNewRef) {
		t.Errorf("pins file = %q", data)
	}
}

func TestPinBuilderImageRejectsMalformedRefBeforeWriting(t *testing.T) {
	content := pinsFixtureContent(pinTestOldRef)
	file := writePinsFixture(t, content)
	err := PinBuilderImage(file, "ghcr.io/edgarcnp/tapbuild-base:latest", "")
	if err == nil || !strings.Contains(err.Error(), "not a pinned tapbuild-base reference") {
		t.Fatalf("error = %v", err)
	}
	data, readErr := os.ReadFile(file)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != content {
		t.Errorf("file changed after rejected ref: %q", data)
	}
}

func TestPinBuilderImageRejectsWrongOwner(t *testing.T) {
	file := writePinsFixture(t, pinsFixtureContent(pinTestOldRef))
	err := PinBuilderImage(file, "ghcr.io/other/tapbuild-base:2026.12.07.108@"+pinTestDigest, "")
	if err == nil || !strings.Contains(err.Error(), "not a pinned tapbuild-base reference") {
		t.Fatalf("error = %v", err)
	}
}

func TestPinBuilderImageRequiresExactlyOneRef(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    string
	}{
		{name: "missing", content: "{}\n", want: "expected exactly one image reference"},
		{name: "multiple", content: pinsFixtureContent(pinTestOldRef) + pinsFixtureContent(pinTestOldRef), want: "found 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := writePinsFixture(t, tc.content)
			err := PinBuilderImage(file, pinTestNewRef, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			data, readErr := os.ReadFile(file)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(data) != tc.content {
				t.Errorf("file changed: %q", data)
			}
		})
	}
}

func TestPinBuilderImageMissingFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "missing.json")
	err := PinBuilderImage(file, pinTestNewRef, "")
	if err == nil || !strings.Contains(err.Error(), "no such pins file") {
		t.Fatalf("error = %v", err)
	}
}

func TestVerifyBuilderImageValidatesRefsBeforeDocker(t *testing.T) {
	pinned := "ghcr.io/edgarcnp/tapbuild-base:2026.12.07.108@" + pinTestDigest
	err := VerifyBuilderImage(context.Background(), "/nonexistent-docker", "ghcr.io/edgarcnp/tapbuild-base:latest", pinned, "commit", "source")
	if err == nil || !strings.Contains(err.Error(), "not a pinned image reference") {
		t.Errorf("not pinned error = %v", err)
	}
	err = VerifyBuilderImage(context.Background(), "/nonexistent-docker", pinned, "ghcr.io/edgarcnp/other:sha-0123456", "commit", "source")
	if err == nil || !strings.Contains(err.Error(), "sha tag does not belong to ghcr.io/edgarcnp/tapbuild-base") {
		t.Errorf("sha tag error = %v", err)
	}
	err = VerifyBuilderImage(context.Background(), "/nonexistent-docker", pinned, "ghcr.io/edgarcnp/tapbuild-base:sha-1234567", "0123456789abcdef", "source")
	if err == nil || !strings.Contains(err.Error(), "does not name commit 0123456") {
		t.Errorf("sha commit binding error = %v", err)
	}
	err = VerifyBuilderImage(context.Background(), "/nonexistent-docker", "ghcr.io/edgarcnp/other:2026.12.07.108@"+pinTestDigest, "ghcr.io/edgarcnp/other:sha-0123456", "0123456789abcdef", "source")
	if err == nil || !strings.Contains(err.Error(), "not a tapbuild-base builder image reference") {
		t.Errorf("foreign image error = %v", err)
	}
}

func TestPinBuilderImageRejectsMalformedJSON(t *testing.T) {
	content := "{ \"image\": \"" + pinTestOldRef + "\",\n"
	file := writePinsFixture(t, content)
	if err := PinBuilderImage(file, pinTestNewRef, ""); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("malformed JSON error = %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Errorf("malformed pins file changed: %q", data)
	}
}
