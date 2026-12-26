package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const loopPatch = "*** Begin Patch\n*** Update File: cart.go\n@@\n-\tfor i := 1; i < len(items); i++ {\n+\tfor i := 0; i < len(items); i++ {\n*** End Patch"

// glm-5.3-flash, 2026-12-26: three correct patches in seven sessions were
// refused because the model wrote more after the end marker.
func TestTextAfterTheEndMarkerDoesNotRefuseThePatch(t *testing.T) {
	for name, tail := range map[string]string{
		"a second end marker":                "\n*** End Patch",
		"an empty header for the same file":  "\n*** Update File: cart.go\n*** End Patch",
		"a second end marker and blank line": "\n\n*** End Patch\n",
	} {
		t.Run(name, func(t *testing.T) {
			hunks, err := parsePatch(loopPatch + tail)
			if err != nil {
				t.Fatal(err)
			}
			if len(hunks) != 1 || hunks[0].path != "cart.go" || len(hunks[0].chunks) != 1 {
				t.Fatalf("want the one edit of cart.go, got %+v", hunks)
			}

			dir := t.TempDir()
			before := "package shop\n\nfunc Total(items []int) (total int) {\n\tfor i := 1; i < len(items); i++ {\n\t\ttotal += items[i]\n\t}\n\treturn total\n}\n"
			if err := os.WriteFile(filepath.Join(dir, "cart.go"), []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := runPatch(t, dir, loopPatch+tail, "cart.go")
			if want := strings.Replace(before, "i := 1", "i := 0", 1); err != nil || got != want {
				t.Fatalf("err %v, file:\n%s", err, got)
			}
		})
	}
}

func TestAPatchAfterTheEndMarkerIsKept(t *testing.T) {
	second := strings.ReplaceAll(loopPatch, "cart.go", "order.go")
	hunks, err := parsePatch(loopPatch + "\n" + second)
	if err != nil {
		t.Fatal(err)
	}
	if len(hunks) != 2 || hunks[1].path != "order.go" {
		t.Fatalf("want both files, got %+v", hunks)
	}
}

func TestAnEmptyHeaderIsStillRefused(t *testing.T) {
	for name, patch := range map[string]string{
		"another file after the end marker": loopPatch + "\n*** Update File: order.go\n*** End Patch",
		"the same file inside the patch":    strings.TrimSuffix(loopPatch, "*** End Patch") + "*** Update File: cart.go\n*** End Patch",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parsePatch(patch); err == nil || !strings.Contains(err.Error(), "is empty") {
				t.Fatalf("want the empty hunk refused, got %v", err)
			}
		})
	}
}
