// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"math"
	"testing"
)

func TestStickToAxis(t *testing.T) {
	cases := []struct {
		v    float32
		want uint8
	}{
		{0, 0x80},
		{-1, 0x00},
		{1, 0xFF},
		{float32(-math.Sqrt2 / 2), 0x25},
		{float32(math.Sqrt2 / 2), 0xDA},
		{-2, 0x00},
		{2, 0xFF},
		{float32(math.NaN()), 0x80},
		{float32(math.Inf(1)), 0x80},
		{float32(math.Inf(-1)), 0x80},
	}
	for _, c := range cases {
		if got := stickToAxis(c.v); got != c.want {
			t.Errorf("stickToAxis(%v) = 0x%02X, want 0x%02X", c.v, got, c.want)
		}
	}
}

func TestClampStick(t *testing.T) {
	// Inside the circle: unchanged.
	if x, y := clampStick(0.5, -0.5); x != 0.5 || y != -0.5 {
		t.Errorf("clampStick(0.5, -0.5) = (%v, %v), want unchanged", x, y)
	}

	// Full square corner: scaled onto the circle, giving the TB43
	// diagonal values.
	x, y := clampStick(1, 1)
	if l := math.Hypot(float64(x), float64(y)); math.Abs(l-1) > 1e-6 {
		t.Errorf("clampStick(1, 1) length = %v, want 1", l)
	}
	if ax, ay := stickToAxis(x), stickToAxis(y); ax != 0xDA || ay != 0xDA {
		t.Errorf("clamped (1, 1) axes = (0x%02X, 0x%02X), want (0xDA, 0xDA)", ax, ay)
	}
	x, y = clampStick(-1, -1)
	if ax, ay := stickToAxis(x), stickToAxis(y); ax != 0x25 || ay != 0x25 {
		t.Errorf("clamped (-1, -1) axes = (0x%02X, 0x%02X), want (0x25, 0x25)", ax, ay)
	}

	// Non-finite: center.
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	for _, in := range [][2]float32{{nan, 0}, {0, nan}, {inf, 0}, {0, -inf}} {
		if x, y := clampStick(in[0], in[1]); x != 0 || y != 0 {
			t.Errorf("clampStick(%v, %v) = (%v, %v), want (0, 0)", in[0], in[1], x, y)
		}
	}
}

func TestTriggerToByte(t *testing.T) {
	cases := []struct {
		v    float32
		want uint8
	}{
		{0, 0},
		{1, 255},
		{0.5, 128},
		{-1, 0},
		{2, 255},
		{float32(math.NaN()), 0},
		{float32(math.Inf(1)), 0},
	}
	for _, c := range cases {
		if got := triggerToByte(c.v); got != c.want {
			t.Errorf("triggerToByte(%v) = %d, want %d", c.v, got, c.want)
		}
	}
}

func TestTrgState(t *testing.T) {
	cases := []struct {
		prev bool
		v    uint8
		want bool
	}{
		{false, 0, false},
		{true, 0, false},
		{true, 84, false},
		{true, 85, true},
		{false, 85, false},
		{true, 120, true},
		{false, 120, false},
		{true, 145, true},
		{false, 145, false},
		{false, 146, true},
		{true, 255, true},
	}
	for _, c := range cases {
		if got := trgState(c.prev, c.v); got != c.want {
			t.Errorf("trgState(%v, %d) = %v, want %v", c.prev, c.v, got, c.want)
		}
	}
}

func TestIPHasPeripheral(t *testing.T) {
	ip := make([]byte, 0x100)
	for i := range ip[ipPeripheralOffset : ipPeripheralOffset+ipPeripheralLen] {
		ip[ipPeripheralOffset+i] = ' '
	}
	copy(ip[ipPeripheralOffset:], "JA")
	if ipHasPeripheral(ip, 'E') {
		t.Error("JA: E reported present")
	}
	if !ipHasPeripheral(ip, 'A') {
		t.Error("JA: A not reported present")
	}

	copy(ip[ipPeripheralOffset:], "JE")
	if !ipHasPeripheral(ip, 'E') {
		t.Error("JE: E not reported present")
	}

	// The last byte of the field counts; the byte after it does not.
	copy(ip[ipPeripheralOffset:], "J ")
	ip[ipPeripheralOffset+ipPeripheralLen-1] = 'E'
	if !ipHasPeripheral(ip, 'E') {
		t.Error("E in the last field byte not reported present")
	}
	ip[ipPeripheralOffset+ipPeripheralLen-1] = ' '
	ip[ipPeripheralOffset+ipPeripheralLen] = 'E'
	if ipHasPeripheral(ip, 'E') {
		t.Error("E past the field reported present")
	}

	if ipHasPeripheral(ip[:ipPeripheralOffset+ipPeripheralLen-1], 'J') {
		t.Error("short image reported a peripheral")
	}
	if ipHasPeripheral(nil, 'J') {
		t.Error("nil image reported a peripheral")
	}
}
