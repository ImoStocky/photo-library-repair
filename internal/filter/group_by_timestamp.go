package filter

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

type timedItem struct {
	walkItem
	at time.Time
}

// phaseGroupByTimestamp clusters survivors by capture gap per sublocation and
// moves each run into a start-formatted subfolder_name directory.
func phaseGroupByTimestamp(ctx context.Context, root string, rs *Ruleset, denier *Denier, opts DirOpts, rep *DirReport) error {
	if rs == nil || !rs.HasGroupByTimestamp || opts.ClassMover == nil {
		return nil
	}
	skipDirs := rs.CategoryDirs()
	if skipDirs == nil {
		skipDirs = map[string]bool{}
	}
	var firstErr error
	for _, rule := range rs.Rules {
		if !rule.GroupByTimestamp {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		items, err := listRuleLocation(root, rule, denier, skipDirs)
		if err != nil {
			rep.Errors++
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if opts.Limit > 0 && len(items) > opts.Limit {
			items = items[:opts.Limit]
		}
		timed, errs := loadTimedMatches(items, rule, opts.Exif)
		rep.Errors += errs
		// Bucket by parent directory (sublocation).
		buckets := map[string][]timedItem{}
		for _, it := range timed {
			parent := filepath.ToSlash(filepath.Dir(it.rel))
			if parent == "." {
				parent = ""
			}
			buckets[parent] = append(buckets[parent], it)
		}
		parents := make([]string, 0, len(buckets))
		for p := range buckets {
			parents = append(parents, p)
		}
		sort.Strings(parents)
		for _, parent := range parents {
			group := buckets[parent]
			sort.Slice(group, func(i, j int) bool {
				if group[i].at.Equal(group[j].at) {
					return group[i].rel < group[j].rel
				}
				return group[i].at.Before(group[j].at)
			})
			runs := splitByGap(group, rule.Gap)
			for _, run := range runs {
				if len(run) == 0 {
					continue
				}
				start := run[0].at
				label, err := ExpandTimeFormat(rule.SubfolderName, start)
				if err != nil {
					rep.Errors++
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				for _, it := range run {
					if err := ctx.Err(); err != nil {
						return err
					}
					_, toRel, err := opts.ClassMover.MoveInSublocation(
						it.path, it.rel, rule.Name, label, ActionMove, rule.Tag, it.size)
					if err != nil {
						rep.Errors++
						if firstErr == nil {
							firstErr = err
						}
						continue
					}
					rep.Moved[rule.Name]++
					rep.MoveRels = append(rep.MoveRels, ClassifyMove{
						FromRel: it.rel,
						ToRel:   toRel,
						Label:   label,
						Rule:    rule.Name,
					})
				}
			}
		}
	}
	return firstErr
}

func loadTimedMatches(items []walkItem, rule compiledRule, exif ExifLoader) ([]timedItem, int) {
	var out []timedItem
	errs := 0
	for _, it := range items {
		info, err := LoadImageInfo(it.path, it.rel, exif)
		if err != nil {
			if format, nonPhoto := nonPhotoFormat(it.path); nonPhoto {
				info = &ImageInfo{
					Path: it.path, RelPath: it.rel, Size: it.size, Format: format,
				}
			} else {
				errs++
				continue
			}
		}
		if !rule.Match(info) {
			continue
		}
		at, ok := CaptureTime(info)
		if !ok {
			continue // leave in place; no invented times
		}
		out = append(out, timedItem{walkItem: it, at: at})
	}
	return out, errs
}

func splitByGap(sorted []timedItem, gap time.Duration) [][]timedItem {
	if len(sorted) == 0 {
		return nil
	}
	var runs [][]timedItem
	cur := []timedItem{sorted[0]}
	for i := 1; i < len(sorted); i++ {
		if sorted[i].at.Sub(sorted[i-1].at) >= gap {
			runs = append(runs, cur)
			cur = nil
		}
		cur = append(cur, sorted[i])
	}
	runs = append(runs, cur)
	return runs
}

// listRuleLocation lists image files under rule.From with rule.Recursive.
func listRuleLocation(root string, rule compiledRule, denier *Denier, skipDirs map[string]bool) ([]walkItem, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	from := rule.From
	if from == "" || from == "." {
		from = ""
	}
	base := abs
	if from != "" {
		base = filepath.Join(abs, filepath.FromSlash(from))
	}
	fi, err := os.Stat(base)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("from %q is not a directory", rule.From)
	}

	var items []walkItem
	if !rule.Recursive {
		entries, err := os.ReadDir(base)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() || !e.Type().IsRegular() {
				continue
			}
			name := e.Name()
			if strings.EqualFold(name, "report.json") ||
				strings.EqualFold(name, classifyManifestName) ||
				strings.EqualFold(name, "manifest.jsonl") {
				continue
			}
			if !libraryExts[strings.ToLower(filepath.Ext(name))] {
				continue
			}
			path := filepath.Join(base, name)
			rel, err := filepath.Rel(abs, path)
			if err != nil {
				continue
			}
			rel = filepath.ToSlash(rel)
			if !rule.Covers(rel) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			items = append(items, walkItem{path: path, rel: rel, size: info.Size()})
		}
		return items, nil
	}

	err = filepath.WalkDir(base, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if denier != nil && IsUnder(path, denier.DeniedDir) {
				return filepath.SkipDir
			}
			if path == base {
				return nil
			}
			name := d.Name()
			if skipDirs[name] {
				return filepath.SkipDir
			}
			if rule.SubfolderRE != nil && rule.SubfolderRE.MatchString(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if denier != nil && IsUnder(path, denier.DeniedDir) {
			return nil
		}
		if strings.EqualFold(d.Name(), "report.json") ||
			strings.EqualFold(d.Name(), classifyManifestName) ||
			strings.EqualFold(d.Name(), "manifest.jsonl") {
			return nil
		}
		if !libraryExts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		rel, err := filepath.Rel(abs, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if underCategory(rel, skipDirs) {
			return nil
		}
		// Skip files already under a timestamp subfolder for this rule.
		if underTimestampFolder(rel, rule.SubfolderRE) {
			return nil
		}
		if !rule.Covers(rel) {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		items = append(items, walkItem{path: path, rel: rel, size: info.Size()})
		return nil
	})
	return items, err
}

func underTimestampFolder(rel string, re *regexp.Regexp) bool {
	if re == nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 {
		return false
	}
	// Any path segment that looks like a produced subfolder name.
	return slices.ContainsFunc(parts[:len(parts)-1], re.MatchString)
}
