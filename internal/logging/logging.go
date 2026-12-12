package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

const (
	maxLogBytes = 10 << 20
	logBackups  = 3
)

func Open(dataDir string) (*slog.Logger, io.Closer, error) {
	directory := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, nil, err
	}
	path := filepath.Join(directory, "course-generator.jsonl")
	if err := rotate(path); err != nil {
		return nil, nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, err
	}
	logger := slog.New(slog.NewJSONHandler(file, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return logger, file, nil
}

func rotate(path string) error {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() < maxLogBytes {
		return nil
	}
	if err = os.Remove(fmt.Sprintf("%s.%d", path, logBackups)); err != nil && !os.IsNotExist(err) {
		return err
	}
	for index := logBackups - 1; index >= 1; index-- {
		source := fmt.Sprintf("%s.%d", path, index)
		destination := fmt.Sprintf("%s.%d", path, index+1)
		if err = os.Rename(source, destination); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Rename(path, path+".1")
}
