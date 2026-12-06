//go:build windows

package ocr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
)

const createNoWindow = 0x08000000

const windowsOCRWorkerScript = `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime

$null = [Windows.Graphics.Imaging.BitmapDecoder, Windows.Graphics.Imaging, ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.SoftwareBitmap, Windows.Graphics.Imaging, ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapPixelFormat, Windows.Graphics.Imaging, ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapAlphaMode, Windows.Graphics.Imaging, ContentType=WindowsRuntime]
$null = [Windows.Media.Ocr.OcrEngine, Windows.Media.Ocr, ContentType=WindowsRuntime]
$null = [Windows.Media.Ocr.OcrResult, Windows.Media.Ocr, ContentType=WindowsRuntime]

$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and
    $_.GetParameters().Count -eq 1 -and
    $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`1" + `'
})[0]

function Await-WinRT($op, [Type]$resultType) {
    $task = $asTaskGeneric.MakeGenericMethod($resultType).Invoke($null, @($op))
    $task.Wait()
    return $task.Result
}

$engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
if ($null -eq $engine) {
    [Console]::Out.WriteLine((@{ text = ''; error = 'No Windows OCR language pack available' } | ConvertTo-Json -Compress))
    exit 1
}

[Console]::Out.WriteLine((@{ text = ''; error = ''; ready = $true } | ConvertTo-Json -Compress))
[Console]::Out.Flush()

while ($null -ne ($line = [Console]::In.ReadLine())) {
    $path = $line.Trim()
    if ($path -eq '') { continue }
    if ($path -eq '__EXIT__') { break }
    $fs = $null
    $stream = $null
    try {
        $fs = [System.IO.File]::OpenRead($path)
        $stream = [System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream($fs)
        $decoder = Await-WinRT ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
        $bitmap = Await-WinRT ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
        try {
            if ($bitmap.BitmapPixelFormat -ne [Windows.Graphics.Imaging.BitmapPixelFormat]::Bgra8 -or $bitmap.BitmapAlphaMode -ne [Windows.Graphics.Imaging.BitmapAlphaMode]::Premultiplied) {
                $converted = [Windows.Graphics.Imaging.SoftwareBitmap]::Convert(
                    $bitmap,
                    [Windows.Graphics.Imaging.BitmapPixelFormat]::Bgra8,
                    [Windows.Graphics.Imaging.BitmapAlphaMode]::Premultiplied
                )
                $bitmap.Dispose()
                $bitmap = $converted
            }
            $result = Await-WinRT ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])
            $text = if ($null -ne $result -and $null -ne $result.Text) { $result.Text } else { '' }
            [Console]::Out.WriteLine((@{ text = $text; error = '' } | ConvertTo-Json -Compress))
        } finally {
            if ($null -ne $bitmap) { $bitmap.Dispose() }
        }
    } catch {
        [Console]::Out.WriteLine((@{ text = ''; error = $_.Exception.Message } | ConvertTo-Json -Compress))
    } finally {
        if ($null -ne $stream) { $stream.Dispose() }
        if ($null -ne $fs) { $fs.Dispose() }
    }
    [Console]::Out.Flush()
}
`

type ocrResponse struct {
	Text  string `json:"text"`
	Error string `json:"error"`
	Ready bool   `json:"ready,omitempty"`
}

// WindowsRecognizer extracts text using Windows Native OCR (Windows.Media.Ocr.OcrEngine)
// via a single persistent hidden PowerShell worker so WinRT assemblies load once.
type WindowsRecognizer struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   *bufio.Scanner
	tempDir  string
	tempFile string
	closed   bool
}

// NewRecognizer initializes the persistent Windows OCR worker.
func NewRecognizer() (Recognizer, error) {
	tempDir, err := os.MkdirTemp("", "screen-translator-ocr-*")
	if err != nil {
		return nil, fmt.Errorf("create ocr temp dir: %w", err)
	}

	r := &WindowsRecognizer{
		tempDir:  tempDir,
		tempFile: filepath.Join(tempDir, "frame.png"),
	}
	if err := r.startWorker(); err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, err
	}
	return r, nil
}

func (r *WindowsRecognizer) startWorker() error {
	scriptPath := filepath.Join(r.tempDir, "worker.ps1")
	if err := os.WriteFile(scriptPath, []byte(windowsOCRWorkerScript), 0600); err != nil {
		return fmt.Errorf("write ocr worker script: %w", err)
	}

	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", scriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open ocr stdin: %w", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open ocr stdout: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start ocr worker: %w", err)
	}

	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	if !scanner.Scan() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if err := scanner.Err(); err != nil {
			return fmt.Errorf("read ocr readiness: %w (%s)", err, stderr.String())
		}
		return fmt.Errorf("ocr worker exited before ready: %s", stderr.String())
	}

	var resp ocrResponse
	if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("parse ocr readiness: %w", err)
	}
	if resp.Error != "" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return errors.New(resp.Error)
	}

	r.cmd = cmd
	r.stdin = stdin
	r.stdout = scanner
	return nil
}

func (r *WindowsRecognizer) stopWorkerLocked() {
	if r.stdin != nil {
		_, _ = io.WriteString(r.stdin, "__EXIT__\n")
		_ = r.stdin.Close()
		r.stdin = nil
	}
	if r.cmd != nil {
		if r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
		_ = r.cmd.Wait()
		r.cmd = nil
	}
	r.stdout = nil
}

// Recognize encodes img as PNG and runs Windows native OCR, respecting ctx cancellation.
func (r *WindowsRecognizer) Recognize(ctx context.Context, img image.Image) (string, error) {
	if img == nil {
		return "", errors.New("image is nil")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err != nil {
		return "", fmt.Errorf("encode png: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return "", errors.New("ocr recognizer is closed")
	}
	if r.cmd == nil {
		if err := r.startWorker(); err != nil {
			return "", err
		}
	}

	if err := os.WriteFile(r.tempFile, buf.Bytes(), 0600); err != nil {
		return "", fmt.Errorf("write frame png: %w", err)
	}

	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		if _, err := io.WriteString(r.stdin, r.tempFile+"\n"); err != nil {
			done <- result{err: fmt.Errorf("send frame path: %w", err)}
			return
		}
		if !r.stdout.Scan() {
			if err := r.stdout.Err(); err != nil {
				done <- result{err: fmt.Errorf("read ocr output: %w", err)}
				return
			}
			done <- result{err: errors.New("ocr worker terminated unexpectedly")}
			return
		}
		var resp ocrResponse
		if err := json.Unmarshal(r.stdout.Bytes(), &resp); err != nil {
			done <- result{err: fmt.Errorf("parse ocr response: %w", err)}
			return
		}
		if resp.Error != "" {
			done <- result{err: errors.New(resp.Error)}
			return
		}
		done <- result{text: resp.Text}
	}()

	select {
	case <-ctx.Done():
		// Restart worker so any in-flight scan does not desynchronize future responses.
		r.stopWorkerLocked()
		return "", ctx.Err()
	case res := <-done:
		if res.err != nil {
			r.stopWorkerLocked()
			return "", res.err
		}
		return res.text, nil
	}
}

// Close shuts down the persistent OCR worker and removes temporary files.
func (r *WindowsRecognizer) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return nil
	}
	r.closed = true
	r.stopWorkerLocked()
	if r.tempDir != "" {
		return os.RemoveAll(r.tempDir)
	}
	return nil
}
