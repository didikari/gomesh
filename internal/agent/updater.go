package agent

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// SelfUpdate downloads the new agent binary from downloadURL and atomically replaces the current executable.
// Returns the resolved executable path on success so the caller can trigger a restart.
func SelfUpdate(downloadURL string) (string, error) {
	execPath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("failed resolving executable path: %w", err)
	}
	if realPath, err := filepath.EvalSymlinks(execPath); err == nil {
		execPath = realPath
	}

	if err := SelfUpdateToPath(downloadURL, execPath); err != nil {
		return "", err
	}
	return execPath, nil
}

// SelfUpdateToPath downloads a binary from downloadURL and atomically replaces targetPath,
// moving the previous binary to targetPath + ".old" and rolling back if replacement fails.
func SelfUpdateToPath(downloadURL, targetPath string) error {
	if downloadURL == "" {
		return fmt.Errorf("empty download URL")
	}

	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Get(downloadURL)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server returned HTTP %d", resp.StatusCode)
	}

	newPath := targetPath + ".new"
	oldPath := targetPath + ".old"
	_ = os.Remove(newPath)

	out, err := os.OpenFile(newPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return fmt.Errorf("failed creating temp update file: %w", err)
	}

	n, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("failed writing update binary: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("failed closing update binary: %w", closeErr)
	}
	if n == 0 {
		_ = os.Remove(newPath)
		return fmt.Errorf("downloaded update binary is empty")
	}

	_ = os.Remove(oldPath)
	if _, err := os.Stat(targetPath); err == nil {
		if err := os.Rename(targetPath, oldPath); err != nil {
			_ = os.Remove(newPath)
			return fmt.Errorf("failed moving existing binary aside: %w", err)
		}
	}

	if err := os.Rename(newPath, targetPath); err != nil {
		// Roll back original binary if final swap fails
		_ = os.Rename(oldPath, targetPath)
		_ = os.Remove(newPath)
		return fmt.Errorf("failed activating updated binary: %w", err)
	}

	return nil
}
