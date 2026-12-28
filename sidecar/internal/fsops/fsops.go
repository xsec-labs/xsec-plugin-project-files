package fsops

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	MaxReadBytes      = 1 << 20
	DefaultSearchMax  = 100
	HardSearchMax     = 500
	maxSearchFileSize = 512 << 10
)

// Entry represents a file or directory inside the bound project root.
type Entry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size"`
}

// FileContent is returned by Read for a UTF-8 text file.
type FileContent struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Content string `json:"content"`
}

// SearchMatch is a single line match returned by Search.
type SearchMatch struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// ResolveSafe resolves rel inside root and rejects absolute paths, .. traversal, and symlink escapes.
func ResolveSafe(root, rel string) (string, string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("工作区根目录不可访问: %w", err)
	}
	cleanRel := strings.TrimSpace(rel)
	if cleanRel == "" || cleanRel == "." {
		return realRoot, "", nil
	}
	if filepath.IsAbs(cleanRel) || filepath.VolumeName(cleanRel) != "" || strings.HasPrefix(cleanRel, "/") || strings.HasPrefix(cleanRel, `\`) {
		return "", "", errors.New("路径必须相对于项目根目录")
	}
	joined := filepath.Join(realRoot, filepath.Clean(cleanRel))
	if !withinRoot(realRoot, joined) {
		return "", "", errors.New("拒绝访问项目根目录之外的路径")
	}
	realTarget, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return "", "", fmt.Errorf("目标路径不存在或不可访问: %w", err)
	}
	if !withinRoot(realRoot, realTarget) {
		return "", "", errors.New("拒绝通过符号链接访问项目根目录之外的路径")
	}
	relOut, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return "", "", err
	}
	if relOut == "." {
		relOut = ""
	}
	return realTarget, filepath.ToSlash(relOut), nil
}

func withinRoot(root, target string) bool {
	if target == root {
		return true
	}
	return strings.HasPrefix(target, root+string(filepath.Separator))
}

// List lists direct children of rel under root, sorted directories first then alphabetically.
func List(root, rel string) ([]Entry, error) {
	targetDir, relPrefix, err := ResolveSafe(root, rel)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(targetDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("目标路径不是目录")
	}
	items, err := os.ReadDir(targetDir)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(items))
	for _, item := range items {
		childRel := item.Name()
		if relPrefix != "" {
			childRel = relPrefix + "/" + item.Name()
		}
		resolved, _, err := ResolveSafe(root, childRel)
		if err != nil {
			continue // Skip broken or escaping symlinks without leaking outside paths.
		}
		st, err := os.Stat(resolved)
		if err != nil {
			continue
		}
		entries = append(entries, Entry{
			Name:  item.Name(),
			Path:  childRel,
			IsDir: st.IsDir(),
			Size:  st.Size(),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

// Read loads a UTF-8 text file within root up to MaxReadBytes.
func Read(root, rel string) (FileContent, error) {
	if strings.TrimSpace(rel) == "" {
		return FileContent{}, errors.New("path 不能为空")
	}
	target, cleanRel, err := ResolveSafe(root, rel)
	if err != nil {
		return FileContent{}, err
	}
	f, err := os.Open(target)
	if err != nil {
		return FileContent{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return FileContent{}, err
	}
	if info.IsDir() {
		return FileContent{}, errors.New("不能将目录作为文本文件读取")
	}
	if info.Size() > MaxReadBytes {
		return FileContent{}, errors.New("文件超过 1 MiB 只读预览上限")
	}
	raw, err := io.ReadAll(io.LimitReader(f, MaxReadBytes+1))
	if err != nil {
		return FileContent{}, err
	}
	if len(raw) > MaxReadBytes {
		return FileContent{}, errors.New("文件超过 1 MiB 只读预览上限")
	}
	if !utf8.Valid(raw) {
		return FileContent{}, errors.New("文件不是有效的 UTF-8 文本，无法预览")
	}
	return FileContent{
		Path:    cleanRel,
		Name:    filepath.Base(target),
		Size:    int64(len(raw)),
		Content: string(raw),
	}, nil
}

// Search performs a case-insensitive substring search across UTF-8 files inside root.
func Search(root, query string, maxResults int) ([]SearchMatch, error) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return nil, errors.New("query 不能为空")
	}
	if maxResults <= 0 {
		maxResults = DefaultSearchMax
	}
	if maxResults > HardSearchMax {
		maxResults = HardSearchMax
	}
	realRoot, _, err := ResolveSafe(root, "")
	if err != nil {
		return nil, err
	}
	matches := make([]SearchMatch, 0)
	err = filepath.WalkDir(realRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if len(matches) >= maxResults {
			return fs.SkipAll
		}
		rel, err := filepath.Rel(realRoot, path)
		if err != nil {
			return nil
		}
		matches = appendFileMatches(matches, path, filepath.ToSlash(rel), needle, maxResults)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return matches, nil
}

func appendFileMatches(matches []SearchMatch, fullPath, relPath, needle string, limit int) []SearchMatch {
	info, err := os.Stat(fullPath)
	if err != nil || info.Size() > maxSearchFileSize {
		return matches
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return matches
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		if !utf8.ValidString(line) {
			return matches
		}
		if strings.Contains(strings.ToLower(line), needle) {
			matches = append(matches, SearchMatch{Path: relPath, Line: lineNo, Text: line})
			if len(matches) >= limit {
				return matches
			}
		}
	}
	return matches
}
