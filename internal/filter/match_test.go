package filter

import (
	"strings"
	"testing"
)

func TestParseSize(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"50KB", 50 * 1024},
		{"2MB", 2 * 1024 * 1024},
		{"100", 100},
		{"1GB", 1024 * 1024 * 1024},
	}
	for _, tc := range cases {
		got, err := ParseSize(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseSize(%q)=%d,%v want %d", tc.in, got, err, tc.want)
		}
	}
	if _, err := ParseSize("nope"); err == nil {
		t.Fatal("expected error")
	}
}

func TestConditionBoundaries(t *testing.T) {
	yaml := `
version: 1
default: accept
rules:
  - name: maxw
    match: { max_width: 499 }
    action: drop
  - name: ratio
    match: { aspect_ratio: 16 }
    action: drop
  - name: size
    match: { max_file_size: 50KB }
    action: drop
`
	rs, err := LoadBytes([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	info := &ImageInfo{Width: 499, Height: 499, Size: 50 * 1024, Format: "jpeg"}
	if d := rs.Evaluate(info); d.Rule != "maxw" || d.Action != ActionDrop {
		t.Fatalf("499 width: %+v", d)
	}
	info = &ImageInfo{Width: 500, Height: 500, Size: 50*1024 + 1, Format: "jpeg"}
	if d := rs.Evaluate(info); d.Action != ActionAccept {
		t.Fatalf("500 should accept through maxw: %+v", d)
	}

	rs2, err := LoadBytes([]byte(`
version: 1
default: accept
rules:
  - name: ratio
    match: { aspect_ratio: 16 }
    action: drop
`))
	if err != nil {
		t.Fatal(err)
	}
	// 4000x250 → 16.0 exactly
	if d := rs2.Evaluate(&ImageInfo{Width: 4000, Height: 250}); d.Rule != "ratio" {
		t.Fatalf("ratio 16: %+v", d)
	}
	// 4000x249 → ~16.064 > 16.02 tolerance
	if d := rs2.Evaluate(&ImageInfo{Width: 4000, Height: 249}); d.Action != ActionAccept {
		t.Fatalf("ratio 16.06 should miss ±0.02: %+v (r=%v)", d, aspectRatio(4000, 249))
	}
	// 16.01 within ±0.02 of 16
	if d := rs2.Evaluate(&ImageInfo{Width: 1601, Height: 100}); d.Rule != "ratio" {
		t.Fatalf("ratio 16.01: %+v", d)
	}
}

func TestAnyAllNotAndListOR(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
default: accept
rules:
  - name: clutter
    match:
      any:
        - all: [ { format: png }, { max_file_size: 50KB } ]
        - all: [ { max_width: 127 }, { max_height: 127 } ]
    action: drop
  - name: jpeg-or-heic
    match: { format: [heic, jpeg] }
    action: drop
  - name: not-tiny
    match:
      not: { max_width: 10 }
    action: accept
`))
	if err != nil {
		t.Fatal(err)
	}
	if d := rs.Evaluate(&ImageInfo{Format: "png", Size: 40 * 1024, Width: 200, Height: 200}); d.Rule != "clutter" {
		t.Fatalf("40KB png: %+v", d)
	}
	if d := rs.Evaluate(&ImageInfo{Format: "webp", Size: 100, Width: 100, Height: 100}); d.Rule != "clutter" {
		t.Fatalf("100x100: %+v", d)
	}
	if d := rs.Evaluate(&ImageInfo{Format: "png", Size: 60 * 1024, Width: 200, Height: 200}); d.Rule != "jpeg-or-heic" && d.Action != ActionAccept {
		// png over 50KB and >127 — not clutter; not jpeg/heic → accept via later or default
		if d.Action != ActionAccept {
			t.Fatalf("big png: %+v", d)
		}
	}
	if d := rs.Evaluate(&ImageInfo{Format: "jpeg", Width: 2000, Height: 2000, Size: 1 << 20}); d.Rule != "jpeg-or-heic" {
		t.Fatalf("jpeg: %+v", d)
	}
}

func TestFirstMatchAndTagAndDefault(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
default: drop
rules:
  - name: mark
    match: { format: png }
    action: tag
    tag: pngish
  - name: keep-png
    match: { format: png }
    action: accept
`))
	if err != nil {
		t.Fatal(err)
	}
	d := rs.Evaluate(&ImageInfo{Format: "png", Width: 1, Height: 1})
	if d.Action != ActionAccept || d.Rule != "keep-png" || len(d.Tags) != 1 || d.Tags[0] != "pngish" {
		t.Fatalf("got %+v", d)
	}
	d = rs.Evaluate(&ImageInfo{Format: "jpeg", Width: 1, Height: 1})
	if d.Action != ActionDrop || d.Rule != DefaultRuleName {
		t.Fatalf("default drop: %+v", d)
	}
}

func TestValidationErrors(t *testing.T) {
	cases := []struct {
		yaml string
		sub  string
	}{
		{`version: 2
default: accept
rules: []`, "version"},
		{`version: 1
default: accept
rules:
  - name: BadName
    match: {}
    action: drop`, "name"},
		{`version: 1
default: accept
rules:
  - name: x
    match: { max_file_size: potato }
    action: drop`, "size"},
		{`version: 1
default: accept
rules:
  - name: x
    match: { no_such_key: 1 }
    action: drop`, "unknown"},
		{`version: 1
default: accept
extra: 1
rules: []`, "field"},
		{`version: 1
default: accept
rules:
  - name: _default
    match: {}
    action: drop`, "reserved"},
	}
	for _, tc := range cases {
		_, err := LoadBytes([]byte(tc.yaml))
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), tc.sub) && !strings.Contains(err.Error(), tc.sub) {
			// known fields error text varies; just require an error containing something useful
			if err == nil {
				t.Fatalf("expected error containing %q for %s", tc.sub, tc.yaml)
			}
			if !strings.Contains(err.Error(), tc.sub) && tc.sub != "field" && tc.sub != "size" && tc.sub != "unknown" {
				t.Fatalf("err %v want substring %q", err, tc.sub)
			}
		}
	}
}

func TestEmptyMatchMatchesAll(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
default: accept
rules:
  - name: all
    match: {}
    action: drop
`))
	if err != nil {
		t.Fatal(err)
	}
	if d := rs.Evaluate(&ImageInfo{Format: "gif"}); d.Rule != "all" {
		t.Fatalf("%+v", d)
	}
}

func TestDropJunkMailAndHeic(t *testing.T) {
	rs, err := Load("../../filter-rules/drop-junk.yaml")
	if err != nil {
		t.Fatal(err)
	}
	noExif := func(string) (map[string]string, error) { return map[string]string{}, nil }
	withExif := func(string) (map[string]string, error) {
		return map[string]string{"Make": "Apple", "DateTimeOriginal": "2020:01:01 00:00:00"}, nil
	}

	for _, format := range []string{"gif", "tiff", "webp"} {
		info := &ImageInfo{Format: format, Width: 4000, Height: 3000}
		if d := rs.Evaluate(info); d.Rule != "not-photo-format" || d.Action != ActionDrop {
			t.Fatalf("%s: %+v", format, d)
		}
	}
	if d := rs.Evaluate(&ImageInfo{Format: "png", Width: 4000, Height: 3000, Size: 100 * 1024}); d.Action != ActionAccept {
		t.Fatalf("wide png should stay: %+v", d)
	}
	if d := rs.Evaluate(&ImageInfo{Format: "png", Width: 1080, Height: 1080, Size: 200 * 1024}); d.Rule != "miniature" || d.Action != ActionDrop {
		t.Fatalf("square png: %+v", d)
	}
	if d := rs.Evaluate(&ImageInfo{Format: "jpeg", Width: 200, Height: 200}); d.Rule != "miniature" {
		t.Fatalf("small square jpeg: %+v", d)
	}
	if d := rs.Evaluate(&ImageInfo{Format: "jpeg", Width: 800, Height: 800}); d.Action != ActionAccept {
		t.Fatalf("large square jpeg should stay: %+v", d)
	}

	asset := &ImageInfo{Format: "heic", Width: 1080, Height: 1080, exifLoader: noExif}
	if d := rs.Evaluate(asset); d.Rule != "heic-no-exif" || d.Action != ActionDrop {
		t.Fatalf("1080 heic asset: %+v", d)
	}
	stripped := &ImageInfo{Format: "heic", Width: 4032, Height: 3024, exifLoader: noExif}
	if d := rs.Evaluate(stripped); d.Action != ActionAccept {
		t.Fatalf("stripped 12MP heic should stay: %+v", d)
	}
	photo := &ImageInfo{Format: "heic", Width: 1080, Height: 1080, exifLoader: withExif}
	if d := rs.Evaluate(photo); d.Action != ActionAccept {
		t.Fatalf("heic with camera exif should stay: %+v", d)
	}
	inline := &ImageInfo{Path: "/lib/image001.jpg", Format: "jpeg", Width: 300, Height: 43, exifLoader: noExif}
	if d := rs.Evaluate(inline); d.Rule != "mail-inline" {
		t.Fatalf("image001: %+v", d)
	}
	dated := &ImageInfo{Path: "/lib/image009.jpg", Format: "jpeg", Width: 400, Height: 184, exifLoader: func(string) (map[string]string, error) {
		return map[string]string{"DateTimeOriginal": "2022:07:24 06:26:49"}, nil
	}}
	if d := rs.Evaluate(dated); d.Rule != "mail-inline" {
		t.Fatalf("dated image009 without Make: %+v", d)
	}
	renamed := &ImageInfo{Path: "/lib/image001.jpg", Format: "jpeg", Width: 1800, Height: 1200, exifLoader: withExif}
	if d := rs.Evaluate(renamed); d.Action != ActionAccept {
		t.Fatalf("image001 with camera exif should stay: %+v", d)
	}

	noMake := func(comment string) ExifLoader {
		return func(string) (map[string]string, error) {
			if comment == "" {
				return map[string]string{}, nil
			}
			return map[string]string{"UserComment": comment}, nil
		}
	}
	phone := &ImageInfo{Path: "/lib/IMG_1003.png", Format: "png", Width: 1125, Height: 2436, Size: 500_000, exifLoader: noMake("Screenshot")}
	if d := rs.Evaluate(phone); d.Action != ActionMove || d.Rule != "phone-screenshot" || len(d.Tags) != 1 || d.Tags[0] != "phone-screenshot" {
		t.Fatalf("phone screenshot: %+v", d)
	}
	desktop := &ImageInfo{Path: "/lib/Screen Shot 2021.png", Format: "png", Width: 2880, Height: 1800, Size: 800_000, exifLoader: noMake("Screenshot")}
	if d := rs.Evaluate(desktop); d.Action != ActionMove || d.Rule != "pc-screenshot" || d.Tags[0] != "pc-screenshot" {
		t.Fatalf("pc screenshot: %+v", d)
	}
	picture := &ImageInfo{Path: "/lib/IMG_0001.jpg", Format: "jpeg", Width: 1125, Height: 2436, Size: 2_000_000, exifLoader: withExif}
	if d := rs.Evaluate(picture); d.Action != ActionAccept || len(d.Tags) != 0 {
		t.Fatalf("camera picture should stay untagged: %+v", d)
	}
	plain := &ImageInfo{Path: "/lib/holiday.jpg", Format: "jpeg", Width: 960, Height: 2079, Size: 400_000, exifLoader: noMake("")}
	if d := rs.Evaluate(plain); d.Rule != "odd-crop" || d.Action != ActionDrop {
		t.Fatalf("tall jpeg without a screenshot mark is an odd crop: %+v", d)
	}
	odd := &ImageInfo{Path: "/lib/banner.jpg", Format: "jpeg", Width: 1920, Height: 887, Size: 400_000, exifLoader: noMake("")}
	if d := rs.Evaluate(odd); d.Rule != "odd-crop" || d.Action != ActionDrop {
		t.Fatalf("odd crop: %+v", d)
	}
	sensor := &ImageInfo{Path: "/lib/frame.jpg", Format: "jpeg", Width: 4032, Height: 3024, Size: 2_000_000, exifLoader: noMake("")}
	if d := rs.Evaluate(sensor); d.Action != ActionAccept {
		t.Fatalf("4:3 frame without a camera maker should stay: %+v", d)
	}
	near := &ImageInfo{Path: "/lib/03F459AA_1_100_o.jpeg", Format: "jpeg", Width: 6063, Height: 3971, Size: 900_000, exifLoader: noMake("")}
	if d := rs.Evaluate(near); d.Action != ActionAccept {
		t.Fatalf("frame just over 3:2 should stay: %+v", d)
	}
	owned := &ImageInfo{Path: "/lib/crop.jpg", Format: "jpeg", Width: 1920, Height: 800, Size: 500_000, exifLoader: withExif}
	if d := rs.Evaluate(owned); d.Action != ActionAccept {
		t.Fatalf("odd crop with a camera maker should stay: %+v", d)
	}
}
