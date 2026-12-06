package markdown

import (
	"errors"
	"path/filepath"
	"strings"
)

func safeTaskPath(root string, path string) (string, error) {
	if path == "" {
		return "", errors.New("task path is required")
	}

	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}

	taskPath := path
	if !filepath.IsAbs(taskPath) {
		taskPath = filepath.Join(root, taskPath)
	}
	taskPath, err = filepath.Abs(taskPath)
	if err != nil {
		return "", err
	}

	rel, err := filepath.Rel(root, taskPath)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return "", errors.New("task path is outside the Data root")
	}
	if !IsTaskFile(taskPath) {
		return "", errors.New("path is not a Fleet task markdown file")
	}
	return taskPath, nil
}
