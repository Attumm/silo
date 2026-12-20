//go:build windows

package desktop

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func augmentDesktopEnv(baseEnv []string) []string {
	return baseEnv
}

func filesystemRoots() []string {
	var roots []string
	for c := 'A'; c <= 'Z'; c++ {
		drive := string(c) + `:\`
		if st, err := os.Stat(drive); err == nil && st.IsDir() {
			roots = append(roots, drive)
		}
	}
	if len(roots) == 0 {
		return []string{`C:\`}
	}
	return roots
}

func openSystemURL(target string) error {
	if os.Getenv("SILO_DESKTOP_NO_OPEN") == "1" {
		return nil
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func revealSystemPath(absPath string) error {
	if os.Getenv("SILO_DESKTOP_NO_OPEN") == "1" {
		return nil
	}
	cmd := exec.Command("explorer.exe", "/select,"+filepath.Clean(absPath))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func mountWebDAVSystem(port int) error {
	if os.Getenv("SILO_DESKTOP_NO_OPEN") == "1" {
		return nil
	}
	unc := fmt.Sprintf(`\\127.0.0.1@%d\DavWWWRoot\webdav`, port)
	cmd := exec.Command("explorer.exe", unc)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func nativePickerAvailableOS() bool {
	_, err := exec.LookPath("powershell")
	return err == nil
}

func pickFolderNativeOS(initialDir string) (string, bool, bool, error) {
	psPath, err := exec.LookPath("powershell")
	if err != nil {
		return "", false, false, nil
	}
	psScript := `Add-Type -AssemblyName System.Windows.Forms; ` +
		`$d = New-Object System.Windows.Forms.FolderBrowserDialog; ` +
		`$d.Description = 'Choose folder to serve with Silo'; ` +
		`$d.ShowNewFolderButton = $true; ` +
		`if ($env:SILO_INITIAL_DIR -and (Test-Path -LiteralPath $env:SILO_INITIAL_DIR)) { $d.SelectedPath = $env:SILO_INITIAL_DIR }; ` +
		`if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.SelectedPath) }`

	var stdout bytes.Buffer
	cmd := exec.Command(psPath, "-NoProfile", "-NonInteractive", "-STA", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "SILO_INITIAL_DIR="+initialDir)
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return "", false, true, err
	}
	chosen := strings.TrimSpace(stdout.String())
	if chosen == "" {
		return "", true, true, nil
	}
	return filepath.Clean(chosen), false, true, nil
}
