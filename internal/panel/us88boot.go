// Copyright (C) 2026 kewe87
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package panel

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"log"
	"time"

	"github.com/kewe87/casehud/internal/winusb"
)

// Boot picture of the Universal Screen 8.8": the device keeps the file
// /usr/data/boot.jpg but never shows it (hardware test: it always shows the
// vendor logo at power-on), so the app no longer writes it; these helpers stay
// exported for later use. The file is written with the device's
// file-write command, which is a permanent write and has no checks of its
// own on the device side:
//
//   - the path is a constant here and never built from input;
//   - the announced size must match the data exactly (a short transfer leaves
//     the device waiting until it loses power) and stays far below the
//     device's receive buffer, so it is capped at us88BootMax;
//   - header and data go out as one transfer.
//
// The picture is a baseline JPEG in the device's portrait frame (480x1920).

const (
	usOpWriteFile usOp = 0x28
	us88BootPath       = "/usr/data/boot.jpg"
	us88BootMax        = 204800
)

// ErrBootPartial is returned when the boot transfer broke off after (or
// possibly after) some bytes had gone out. The device then waits for the rest
// of the file and does not react until it loses power.
var ErrBootPartial = errors.New("boot picture transfer interrupted: the display may be waiting for data; switch the display off (unplug USB power) and on again")

// us88BootTimeoutMin and us88BootTimeoutPerKB set the write timeout of the
// boot transfer: far above the 1 s of ordinary frames, because a timeout in
// the middle of the transfer is what leaves the device hanging.
const (
	us88BootTimeoutMin   = 10 * time.Second
	us88BootTimeoutPerKB = 50 * time.Millisecond
)

// us88BootTimeoutMS is the transfer timeout for n bytes, in ms.
func us88BootTimeoutMS(n int) int {
	return int(max(us88BootTimeoutMin, time.Duration(n/1024+1)*us88BootTimeoutPerKB) / time.Millisecond)
}

// BootImager is implemented by panels that keep a boot picture of their own.
type BootImager interface {
	Panel
	// SettingsKey identifies the device.
	SettingsKey() string
	// HasBootImage reports whether this device keeps a boot picture.
	HasBootImage() bool
	// WriteBootImage stores img as the boot picture. img is the canvas for
	// rotation (wide 1920x480 or upright 480x1920), turned into the device
	// frame like every other picture. Permanent write: call it rarely. An
	// error wrapping ErrImageWritten means the data went out completely but
	// the device did not confirm it.
	WriteBootImage(img image.Image, rotation int) error
}

// HasBootImage implements BootImager.
func (p *universal88) HasBootImage() bool { return p.mdl().bootLogo }

// us88BootJPEG encodes the portrait frame as a baseline JPEG of at most
// us88BootMax bytes, starting at quality 95 and stepping down by 5.
func us88BootJPEG(frame image.Image) ([]byte, error) {
	var buf bytes.Buffer
	for q := 95; q >= 30; q -= 5 {
		buf.Reset()
		if err := jpeg.Encode(&buf, frame, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() <= us88BootMax {
			return buf.Bytes(), nil
		}
	}
	return nil, fmt.Errorf("boot picture too large (%d bytes)", buf.Len())
}

// bootTransfer is the complete file-write transfer for data: the command
// block (path length and size, both big endian, then the path) followed
// directly by the data.
func (p *universal88) bootTransfer(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > us88BootMax {
		return nil, fmt.Errorf("boot picture has %d bytes (1..%d allowed)", len(data), us88BootMax)
	}
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 || data[len(data)-2] != 0xFF || data[len(data)-1] != 0xD9 {
		return nil, errors.New("boot picture is not a complete JPEG")
	}
	args := make([]byte, 8+len(us88BootPath))
	binary.BigEndian.PutUint32(args[0:4], uint32(len(us88BootPath)))
	binary.BigEndian.PutUint32(args[4:8], uint32(len(data)))
	copy(args[8:], us88BootPath)
	return append(p.seal88(usOpWriteFile, args), data...), nil
}

// WriteBootImage implements BootImager (8.8" only).
func (p *universal88) WriteBootImage(img image.Image, rotation int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.mdl().bootLogo {
		return fmt.Errorf("%s: no boot picture on this model", p.name)
	}
	if p.closed {
		return ErrClosed
	}
	if err := p.checkSize(img.Bounds().Size()); err != nil {
		return err
	}
	jpg, err := us88BootJPEG(p.orientFor(toRGBA(img), rotation))
	if err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	tr, err := p.bootTransfer(jpg)
	if err != nil {
		return fmt.Errorf("%s: %w", p.name, err)
	}
	if err := p.reopen(); err != nil {
		return fmt.Errorf("%s: %w: %w", p.name, ErrClosed, err)
	}
	// No video or layer may be running while the file goes in, and no old
	// reply may be read as its answer.
	if err := p.leaveLayers(); err != nil {
		return err
	}
	p.drain()
	sent, err := p.writeTO(tr, us88BootTimeoutMS(len(tr)))
	if err != nil {
		if sent > 0 || errors.Is(err, winusb.ErrTimeout) {
			// Possibly a partial file on the device: touch nothing (no
			// recover, reopen or init, no retry); only a power cycle helps.
			log.Printf("%s: boot picture: %d of %d bytes sent: %v", p.name, sent, len(tr), err)
			return fmt.Errorf("%w: %s: %d of %d bytes sent: %w", ErrBootPartial, p.name, sent, len(tr), err)
		}
		p.recover() // nothing went out: an ordinary failure
		return fmt.Errorf("%s: boot picture: %w", p.name, err)
	}
	r, err := p.ack()
	if err != nil || len(r) < 2 {
		log.Printf("warning: %s: boot picture sent completely but the device did not confirm it (%v)", p.name, err)
		return fmt.Errorf("%w: %s: boot picture sent, no confirmation", ErrImageWritten, p.name)
	}
	if r[0] != byte(usOpWriteFile) || r[1] != 0xC8 {
		return fmt.Errorf("%s: boot picture: device answered % x", p.name, r[:2])
	}
	return nil
}

// usOpFileSize asks for the size of a file on the device. Read-only: the
// reply carries the size (u32 little endian at [8:12]); 0 means the file is
// missing or empty. Arguments: path length (u32 BE) at [0:4], [4:8] unused,
// the path without a NUL at [8:] (plaintext offset 16).
const usOpFileSize usOp = 0x62

// BootFileSize returns the size of /usr/data/boot.jpg on the 8.8" (0 = no
// file). The path is the constant us88BootPath; nothing is written.
func (p *universal88) BootFileSize() (uint32, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.mdl().bootLogo {
		return 0, fmt.Errorf("%s: no boot picture on this model", p.name)
	}
	if p.closed {
		return 0, ErrClosed
	}
	if err := p.reopen(); err != nil {
		return 0, fmt.Errorf("%s: %w: %w", p.name, ErrClosed, err)
	}
	args := make([]byte, 8+len(us88BootPath))
	binary.BigEndian.PutUint32(args[0:4], uint32(len(us88BootPath)))
	copy(args[8:], us88BootPath)
	c := usCommand{Op: usOpFileSize, Stamp: p.clock.next(), Args: args}
	p.drain()
	if err := p.write(c.seal()); err != nil {
		return 0, fmt.Errorf("%s: file size query: %w", p.name, err)
	}
	buf := make([]byte, 512)
	for i := 0; i < 8; i++ { // bounded: skip stale replies and empty packets
		n, err := p.dev.Read(us88EPIn, buf, us88ReadTO)
		if err != nil {
			p.drain()
			return 0, fmt.Errorf("%s: file size query: %w", p.name, err)
		}
		if n == 0 {
			continue
		}
		r := buf[:n]
		if len(r) >= 12 && r[0] == byte(usOpFileSize) && r[1] == 0xC8 && binary.LittleEndian.Uint32(r[2:6]) == c.Stamp {
			return binary.LittleEndian.Uint32(r[8:12]), nil
		}
	}
	p.drain()
	return 0, fmt.Errorf("%s: file size query: no matching reply", p.name)
}

// usOpDeleteFile deletes a file or directory tree on the device, recursively
// and permanently. It is built in DeleteBootFile only, from the constant
// us88BootPath; nothing else may name this operation (see the source check in
// us88boot_test.go).
const usOpDeleteFile usOp = 0x2A

// BootEraser is implemented by panels whose boot picture CaseHUD can read the
// size of and remove again.
type BootEraser interface {
	BootImager
	// BootFileSize returns the size of the boot file (0 = none).
	BootFileSize() (uint32, error)
	// DeleteBootFile removes the boot file CaseHUD wrote. It takes no path.
	DeleteBootFile() error
}

// DeleteBootFile deletes /usr/data/boot.jpg on the 8.8". The path is the
// constant us88BootPath, the same block layout as the size query. The device's
// answer is not interpreted: the caller checks the result with BootFileSize.
func (p *universal88) DeleteBootFile() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.mdl().bootLogo {
		return fmt.Errorf("%s: no boot picture on this model", p.name)
	}
	if p.closed {
		return ErrClosed
	}
	if err := p.reopen(); err != nil {
		return fmt.Errorf("%s: %w: %w", p.name, ErrClosed, err)
	}
	if err := p.leaveLayers(); err != nil {
		return err
	}
	args := make([]byte, 8+len(us88BootPath))
	binary.BigEndian.PutUint32(args[0:4], uint32(len(us88BootPath)))
	copy(args[8:], us88BootPath)
	p.drain()
	if err := p.write(p.seal88(usOpDeleteFile, args)); err != nil {
		p.recover()
		return fmt.Errorf("%s: delete boot picture: %w", p.name, err)
	}
	if _, err := p.ack(); err != nil {
		log.Printf("%s: delete boot picture: no answer (%v)", p.name, err)
	}
	return nil
}

var _ BootEraser = (*universal88)(nil)
