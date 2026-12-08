//go:build windows

package pty

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsConPTY struct {
	hPC     windows.Handle
	inFile  *os.File
	outFile *os.File
	proc    windows.Handle
	thread  windows.Handle
	mu      sync.Mutex
	closed  bool
}

func (p *windowsConPTY) Read(b []byte) (int, error) {
	return p.outFile.Read(b)
}

func (p *windowsConPTY) Write(b []byte) (int, error) {
	return p.inFile.Write(b)
}

func (p *windowsConPTY) Resize(cols, rows uint16) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.hPC == 0 {
		return nil
	}
	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}
	return windows.ResizePseudoConsole(p.hPC, windows.Coord{
		X: int16(cols),
		Y: int16(rows),
	})
}

func (p *windowsConPTY) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	hPC := p.hPC
	p.hPC = 0
	p.mu.Unlock()

	if hPC != 0 {
		windows.ClosePseudoConsole(hPC)
	}
	if p.inFile != nil {
		_ = p.inFile.Close()
	}
	if p.outFile != nil {
		_ = p.outFile.Close()
	}
	if p.proc != 0 {
		_ = windows.TerminateProcess(p.proc, 0)
		_, _ = windows.WaitForSingleObject(p.proc, 1000)
		_ = windows.CloseHandle(p.proc)
		p.proc = 0
	}
	if p.thread != 0 {
		_ = windows.CloseHandle(p.thread)
		p.thread = 0
	}
	return nil
}

func startConPTY(cols, rows uint16) (PTY, error) {
	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}

	cmdLine := "powershell.exe -NoLogo"
	if _, err := exec.LookPath("powershell.exe"); err != nil {
		cmdLine = "cmd.exe"
	}

	var ptyInRead, ptyInWrite windows.Handle
	if err := windows.CreatePipe(&ptyInRead, &ptyInWrite, nil, 0); err != nil {
		return nil, fmt.Errorf("create input pipe: %w", err)
	}

	var ptyOutRead, ptyOutWrite windows.Handle
	if err := windows.CreatePipe(&ptyOutRead, &ptyOutWrite, nil, 0); err != nil {
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		return nil, fmt.Errorf("create output pipe: %w", err)
	}

	var hPC windows.Handle
	size := windows.Coord{X: int16(cols), Y: int16(rows)}
	if err := windows.CreatePseudoConsole(size, ptyInRead, ptyOutWrite, 0, &hPC); err != nil {
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		_ = windows.CloseHandle(ptyOutWrite)
		return nil, fmt.Errorf("create pseudo console: %w", err)
	}

	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		windows.ClosePseudoConsole(hPC)
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		_ = windows.CloseHandle(ptyOutWrite)
		return nil, fmt.Errorf("init proc thread attr list: %w", err)
	}
	defer attrList.Delete()

	// Note: For PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, lpValue is the HPCON handle value itself.
	if err := attrList.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(hPC), unsafe.Sizeof(hPC)); err != nil {
		windows.ClosePseudoConsole(hPC)
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		_ = windows.CloseHandle(ptyOutWrite)
		return nil, fmt.Errorf("update proc thread attr: %w", err)
	}

	var siEx windows.StartupInfoEx
	siEx.Cb = uint32(unsafe.Sizeof(siEx))
	siEx.Flags = windows.STARTF_USESHOWWINDOW
	siEx.ShowWindow = windows.SW_HIDE
	siEx.ProcThreadAttributeList = attrList.List()

	var pi windows.ProcessInformation
	cmdLinePtr, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		windows.ClosePseudoConsole(hPC)
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		_ = windows.CloseHandle(ptyOutWrite)
		return nil, err
	}

	err = windows.CreateProcess(
		nil,
		cmdLinePtr,
		nil,
		nil,
		false,
		windows.EXTENDED_STARTUPINFO_PRESENT,
		nil,
		nil,
		&siEx.StartupInfo,
		&pi,
	)
	// Close the child-side pipe ends in the parent so EOF works cleanly when ConPTY exits
	_ = windows.CloseHandle(ptyInRead)
	_ = windows.CloseHandle(ptyOutWrite)

	if err != nil {
		windows.ClosePseudoConsole(hPC)
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		return nil, fmt.Errorf("create process under conpty: %w", err)
	}

	return &windowsConPTY{
		hPC:     hPC,
		inFile:  os.NewFile(uintptr(ptyInWrite), "conpty-in"),
		outFile: os.NewFile(uintptr(ptyOutRead), "conpty-out"),
		proc:    pi.Process,
		thread:  pi.Thread,
	}, nil
}

type windowsPipePTY struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
}

func (p *windowsPipePTY) Read(b []byte) (int, error) {
	return p.stdout.Read(b)
}

func (p *windowsPipePTY) Write(b []byte) (int, error) {
	return p.stdin.Write(b)
}

func (p *windowsPipePTY) Close() error {
	_ = p.stdin.Close()
	_ = p.stdout.Close()
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}
	return nil
}

func (p *windowsPipePTY) Resize(cols, rows uint16) error {
	return nil
}

func startPipeFallback() (PTY, error) {
	var cmd *exec.Cmd
	if _, err := exec.LookPath("powershell.exe"); err == nil {
		cmd = exec.Command("powershell.exe", "-NoLogo", "-NoExit", "-Command", "-")
	} else {
		cmd = exec.Command("cmd.exe")
	}
	cmd.Env = os.Environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("failed creating stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("failed creating stdout pipe: %w", err)
	}

	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("failed to start windows shell: %w", err)
	}

	return &windowsPipePTY{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
	}, nil
}

// Start launches an interactive Windows ConPTY shell session, falling back to a hidden pipe shell if ConPTY is unavailable.
func Start(cols, rows uint16) (PTY, error) {
	if p, err := startConPTY(cols, rows); err == nil {
		return p, nil
	}
	return startPipeFallback()
}
