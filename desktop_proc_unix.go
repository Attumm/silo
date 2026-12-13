//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func configureChildProcAttr(_ *exec.Cmd) {}

func signalGracefulStop(p *os.Process) error {
	return p.Signal(os.Interrupt)
}

func augmentDesktopEnv(baseEnv []string) []string {
	extraDirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	out := make([]string, 0, len(baseEnv)+1)
	foundPath := false
	for _, kv := range baseEnv {
		if strings.HasPrefix(kv, "PATH=") {
			foundPath = true
			cur := strings.TrimPrefix(kv, "PATH=")
			parts := strings.Split(cur, string(os.PathListSeparator))
			have := make(map[string]bool, len(parts))
			for _, p := range parts {
				have[p] = true
			}
			for _, d := range extraDirs {
				if !have[d] {
					parts = append(parts, d)
				}
			}
			kv = "PATH=" + strings.Join(parts, string(os.PathListSeparator))
		}
		out = append(out, kv)
	}
	if !foundPath {
		out = append(out, "PATH=/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin")
	}
	return out
}

func filesystemRoots() []string {
	return []string{"/"}
}

func openSystemURL(target string) error {
	if os.Getenv("SILO_DESKTOP_NO_OPEN") == "1" {
		return nil
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", target)
	} else {
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}

func nativePickerAvailable() bool {
	if runtime.GOOS == "darwin" {
		_, err := exec.LookPath("osascript")
		return err == nil
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		return true
	}
	if _, err := exec.LookPath("kdialog"); err == nil {
		return true
	}
	return false
}

func pickFolderNativeOS(initialDir string) (string, bool, bool, error) {
	if runtime.GOOS == "darwin" {
		osaPath, err := exec.LookPath("osascript")
		if err != nil {
			return "", false, false, nil
		}
		script := `POSIX path of (choose folder with prompt "Choose folder to serve with Silo:")`
		args := []string{"-e", script}
		if initialDir != "" {
			if st, err := os.Stat(initialDir); err == nil && st.IsDir() {
				args = []string{
					"-e", "on run argv",
					"-e", `set defLoc to POSIX file (item 1 of argv) as alias`,
					"-e", `POSIX path of (choose folder with prompt "Choose folder to serve with Silo:" default location defLoc)`,
					"-e", "end run",
					initialDir,
				}
			}
		}
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(osaPath, args...)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			errText := strings.ToLower(stderr.String() + " " + err.Error())
			if strings.Contains(errText, "user canceled") || strings.Contains(errText, "-128") {
				return "", true, true, nil
			}
			return "", false, true, err
		}
		chosen := filepath.Clean(strings.TrimSpace(stdout.String()))
		if chosen == "" || chosen == "." {
			return "", true, true, nil
		}
		return chosen, false, true, nil
	}

	if zenityPath, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--directory", "--title=Choose folder to serve with Silo"}
		if initialDir != "" {
			args = append(args, "--filename="+strings.TrimRight(initialDir, "/")+"/")
		}
		out, err := exec.Command(zenityPath, args...).Output()
		if err != nil {
			return "", true, true, nil
		}
		chosen := filepath.Clean(strings.TrimSpace(string(out)))
		return chosen, chosen == "", true, nil
	}

	if kdialogPath, err := exec.LookPath("kdialog"); err == nil {
		start := initialDir
		if start == "" {
			start = "."
		}
		out, err := exec.Command(kdialogPath, "--getexistingdirectory", start, "--title", "Choose folder to serve with Silo").Output()
		if err != nil {
			return "", true, true, nil
		}
		chosen := filepath.Clean(strings.TrimSpace(string(out)))
		return chosen, chosen == "", true, nil
	}

	return "", false, false, nil
}
