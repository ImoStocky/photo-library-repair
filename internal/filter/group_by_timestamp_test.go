package filter

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"photo-library-repair/internal/testimg"
)

func writeEXIFJPEG(t *testing.T, path, dto string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	data := testimg.MakeEXIFJPEG(img, 90, testimg.EXIF{DateTimeOriginal: dto})
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadGroupByTimestampConfig(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
default: accept
rules:
  - name: by-run
    match: { format: [jpeg] }
    action: move
    group_by_timestamp:
      gap: 7d
      subfolder_name: "YYYY-MM-DD"
`))
	if err != nil {
		t.Fatal(err)
	}
	if !rs.HasGroupByTimestamp || !rs.NeedsEXIF {
		t.Fatalf("flags: %+v", rs)
	}
	r := rs.Rules[0]
	if !r.GroupByTimestamp || r.Gap != 7*24*time.Hour || r.SubfolderName != "YYYY-MM-DD" {
		t.Fatalf("rule: %+v", r)
	}
	if !r.LocationSet || r.From != "." || r.Recursive {
		t.Fatalf("default location: set=%v from=%q recursive=%v", r.LocationSet, r.From, r.Recursive)
	}
}

func TestGroupByTimestampIgnoresScreenshotSubdir(t *testing.T) {
	root := t.TempDir()
	writeEXIFJPEG(t, filepath.Join(root, "a.jpg"), "2024:03:15 10:00:00")
	writeEXIFJPEG(t, filepath.Join(root, "b.jpg"), "2024:03:16 11:00:00")
	writeEXIFJPEG(t, filepath.Join(root, "screenshot", "phone.jpg"), "2024:03:15 12:00:00")

	rs, err := LoadBytes([]byte(`
version: 1
default: accept
rules:
  - name: by-run
    match: { format: [jpeg] }
    action: move
    group_by_timestamp:
      gap: 7d
      subfolder_name: "YYYY-MM-DD"
`))
	if err != nil {
		t.Fatal(err)
	}
	denier := NewDenier(filepath.Join(root, "denied"), false, nil)
	defer denier.Close()
	mover := &ClassMover{Root: root}
	defer mover.Close()

	exif := func(path string) (map[string]string, error) {
		info, err := LoadImageInfo(path, filepath.Base(path), nil)
		if err != nil {
			return nil, err
		}
		return info.ExifAll(), nil
	}
	rep, err := FilterDir(t.Context(), root, rs, denier, DirOpts{
		Workers: 2, ClassMover: mover, Exif: exif,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Moved["by-run"] != 2 {
		t.Fatalf("moved=%v errors=%d", rep.Moved, rep.Errors)
	}
	if _, err := os.Stat(filepath.Join(root, "2024-03-15", "a.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "2024-03-15", "b.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "screenshot", "phone.jpg")); err != nil {
		t.Fatal("screenshot should stay put:", err)
	}

	// Second pass is a no-op.
	rep2, err := FilterDir(t.Context(), root, rs, denier, DirOpts{
		Workers: 2, ClassMover: mover, Exif: exif,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Moved["by-run"] != 0 {
		t.Fatalf("second pass moved=%v", rep2.Moved)
	}
}

func TestGroupByTimestampSplitsOnSevenDayGap(t *testing.T) {
	root := t.TempDir()
	writeEXIFJPEG(t, filepath.Join(root, "early.jpg"), "2024:01:01 10:00:00")
	writeEXIFJPEG(t, filepath.Join(root, "late.jpg"), "2024:01:10 10:00:00") // 9 days later

	rs, err := LoadBytes([]byte(`
version: 1
default: accept
rules:
  - name: by-run
    action: move
    group_by_timestamp:
      gap: 7d
`))
	if err != nil {
		t.Fatal(err)
	}
	denier := NewDenier(filepath.Join(root, "denied"), false, nil)
	defer denier.Close()
	mover := &ClassMover{Root: root}
	defer mover.Close()
	rep, err := FilterDir(t.Context(), root, rs, denier, DirOpts{
		Workers: 1, ClassMover: mover,
		Exif: func(path string) (map[string]string, error) {
			info, err := LoadImageInfo(path, filepath.Base(path), nil)
			if err != nil {
				return nil, err
			}
			return info.ExifAll(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Moved["by-run"] != 2 {
		t.Fatalf("moved=%v", rep.Moved)
	}
	if _, err := os.Stat(filepath.Join(root, "2024-01-01", "early.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "2024-01-10", "late.jpg")); err != nil {
		t.Fatal(err)
	}
}

func TestGroupByTimestampRecursivePerSublocation(t *testing.T) {
	root := t.TempDir()
	writeEXIFJPEG(t, filepath.Join(root, "album-a", "a1.jpg"), "2024:06:01 09:00:00")
	writeEXIFJPEG(t, filepath.Join(root, "album-a", "a2.jpg"), "2024:06:02 09:00:00")
	writeEXIFJPEG(t, filepath.Join(root, "album-b", "b1.jpg"), "2024:07:01 09:00:00")

	rs, err := LoadBytes([]byte(`
version: 1
default: accept
rules:
  - name: by-run
    from: .
    recursive: true
    action: move
    group_by_timestamp:
      gap: 7d
      subfolder_name: "YYYY-MM-DD"
`))
	if err != nil {
		t.Fatal(err)
	}
	denier := NewDenier(filepath.Join(root, "denied"), false, nil)
	defer denier.Close()
	mover := &ClassMover{Root: root}
	defer mover.Close()
	_, err = FilterDir(t.Context(), root, rs, denier, DirOpts{
		Workers: 2, ClassMover: mover,
		Exif: func(path string) (map[string]string, error) {
			info, err := LoadImageInfo(path, path, nil)
			if err != nil {
				return nil, err
			}
			return info.ExifAll(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "album-a", "2024-06-01", "a1.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "album-a", "2024-06-01", "a2.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "album-b", "2024-07-01", "b1.jpg")); err != nil {
		t.Fatal(err)
	}
}

func TestGroupByTimestampFlatten(t *testing.T) {
	root := t.TempDir()
	writeEXIFJPEG(t, filepath.Join(root, "shot.jpg"), "2024:03:15 10:00:00")
	rs, err := LoadBytes([]byte(`
version: 1
default: accept
rules:
  - name: by-run
    action: move
    group_by_timestamp: {}
`))
	if err != nil {
		t.Fatal(err)
	}
	denier := NewDenier(filepath.Join(root, "denied"), false, nil)
	defer denier.Close()
	mover := &ClassMover{Root: root}
	_, err = FilterDir(t.Context(), root, rs, denier, DirOpts{
		Workers: 1, ClassMover: mover,
		Exif: func(path string) (map[string]string, error) {
			info, err := LoadImageInfo(path, filepath.Base(path), nil)
			if err != nil {
				return nil, err
			}
			return info.ExifAll(), nil
		},
	})
	mover.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "2024-03-15", "shot.jpg")); err != nil {
		t.Fatal(err)
	}
	rep, err := FlattenClassify(root, FlattenOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Moved != 1 {
		t.Fatalf("flatten moved=%d", rep.Moved)
	}
	if _, err := os.Stat(filepath.Join(root, "shot.jpg")); err != nil {
		t.Fatal(err)
	}
}

func TestSplitByGap(t *testing.T) {
	t0 := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	items := []timedItem{
		{at: t0},
		{at: t0.Add(24 * time.Hour)},
		{at: t0.Add(10 * 24 * time.Hour)},
	}
	runs := splitByGap(items, 7*24*time.Hour)
	if len(runs) != 2 || len(runs[0]) != 2 || len(runs[1]) != 1 {
		t.Fatalf("runs=%v", runs)
	}
}
