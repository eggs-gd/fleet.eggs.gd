package markdown

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()

	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Chmod(perm); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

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
