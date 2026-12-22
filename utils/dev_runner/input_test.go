// Copyright 2026 The erings Authors
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/user-none/erings/core"
)

func TestStickDpadBits(t *testing.T) {
	padMap := buildPadMap()
	const (
		up    = 1 << btnUp
		down  = 1 << btnDown
		left  = 1 << btnLeft
		right = 1 << btnRight
	)
	cases := []struct {
		name string
		x, y float64
		want uint32
	}{
		{"center", 0, 0, 0},
		{"at threshold", 0.25, -0.25, 0},
		{"past threshold left", -0.26, 0, left},
		{"right", 1, 0, right},
		{"up", 0, -1, up},
		{"down", 0, 1, down},
		{"up-right diagonal", 0.7, -0.7, up | right},
		{"down-left diagonal", -0.7, 0.7, down | left},
	}
	for _, c := range cases {
		if got := stickDpadBits(padMap, c.x, c.y); got != c.want {
			t.Errorf("%s: stickDpadBits(%v, %v) = 0x%X, want 0x%X", c.name, c.x, c.y, got, c.want)
		}
	}
}

func TestStickDpadBitsFollowsMap(t *testing.T) {
	// A d-pad direction mapped to another button sets that button's bit.
	padMap := map[int]ebiten.StandardGamepadButton{
		btnStart: ebiten.StandardGamepadButtonLeftTop,
	}
	if got := stickDpadBits(padMap, 0, -1); got != 1<<btnStart {
		t.Errorf("stickDpadBits with Up mapped to Start = 0x%X, want 0x%X", got, uint32(1<<btnStart))
	}
}

func TestSharedInputSetRead(t *testing.T) {
	var si sharedInput
	a := core.AnalogState{StickPresent: true, StickX: 0.5, StickDpad: 1 << btnRight, TriggerL: 1}
	si.set(1, 1<<btnA, a)
	si.set(-1, 0xFFFF, core.AnalogState{StickPresent: true})
	si.set(maxPlayers, 0xFFFF, core.AnalogState{StickPresent: true})

	buttons, analog := si.read()
	if buttons[0] != 0 || analog[0] != (core.AnalogState{}) {
		t.Errorf("player 1 changed: buttons 0x%X, analog %+v", buttons[0], analog[0])
	}
	if buttons[1] != 1<<btnA || analog[1] != a {
		t.Errorf("player 2: buttons 0x%X, analog %+v, want 0x%X, %+v", buttons[1], analog[1], 1<<btnA, a)
	}
}
