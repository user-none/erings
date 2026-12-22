// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package core

import "math"

// Multi Controller (3D pad) support, per TB43.
//
// In analog mode the pad reports peripheral ID $16 (type 1 analog
// device, 6 data bytes): the two standard button bytes, then AX, AY,
// AR and AL. AX/AY are unsigned with center $80, $00 at left/up and $FF
// at right/down. The valid stick area is a circle of radius $80 around
// the center, so a 45 degree full deflection gives $25 / $DA. AR/AL run
// from 0 (released) to 255 (fully pressed). RTRG/LTRG turn off below 85
// and on above 145, and keep their state in between.

// AnalogState is the core's copy of the frontend analog state. The core
// does not import coreif.
type AnalogState struct {
	StickX, StickY float32 // -1..1, negative is left / up
	StickPresent   bool
	StickDpad      uint32 // active-high, same bit layout as SetInput buttons
	TriggerL       float32
	TriggerR       float32
}

// Trigger thresholds from TB43 Figure 2.
const (
	trgOffBelow = 85
	trgOnAbove  = 145
)

// ipPeripheralOffset is the IP header's compatible peripheral field: 16
// character codes, space padded.
const (
	ipPeripheralOffset = 0x50
	ipPeripheralLen    = 16
)

// stickToAxis converts a stick axis value (-1..1, already clamped to the
// unit circle) to the 3D pad's unsigned axis byte. A non-finite value
// gives the center.
func stickToAxis(v float32) uint8 {
	f := float64(v)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0x80
	}
	f = math.Floor(128 + f*128)
	if f < 0 {
		return 0
	}
	if f > 255 {
		return 255
	}
	return uint8(f)
}

// clampStick limits the stick vector to length 1, matching the pad's
// circular valid area. A non-finite component gives the center.
func clampStick(x, y float32) (float32, float32) {
	fx, fy := float64(x), float64(y)
	if math.IsNaN(fx) || math.IsInf(fx, 0) || math.IsNaN(fy) || math.IsInf(fy, 0) {
		return 0, 0
	}
	l := math.Hypot(fx, fy)
	if l <= 1 {
		return x, y
	}
	return float32(fx / l), float32(fy / l)
}

// triggerToByte converts a trigger value (0..1) to the pad's AR/AL byte.
// A non-finite value gives 0.
func triggerToByte(t float32) uint8 {
	f := float64(t)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	f = math.Floor(f*255 + 0.5)
	if f < 0 {
		return 0
	}
	if f > 255 {
		return 255
	}
	return uint8(f)
}

// trgState returns the TRG state for an AL/AR value: on above 145, off
// below 85, otherwise the previous state.
func trgState(prev bool, v uint8) bool {
	switch {
	case v > trgOnAbove:
		return true
	case v < trgOffBelow:
		return false
	}
	return prev
}

// ipHasPeripheral reports whether the IP header's compatible peripheral
// field lists the character c. A short or missing image reports false.
func ipHasPeripheral(ip []byte, c byte) bool {
	if len(ip) < ipPeripheralOffset+ipPeripheralLen {
		return false
	}
	for _, b := range ip[ipPeripheralOffset : ipPeripheralOffset+ipPeripheralLen] {
		if b == c {
			return true
		}
	}
	return false
}
