package main

import (
	"testing"
	"time"
)

func TestSecondTapLandsWhereTheFirstDid(t *testing.T) {
	var s clickSnapper
	t0 := time.Now()
	if x, y := s.snap(0.500, 0.500, t0); x != 0.5 || y != 0.5 {
		t.Fatal("the first click must stay where it is")
	}
	if x, y := s.snap(0.512, 0.497, t0.Add(250*time.Millisecond)); x != 0.5 || y != 0.5 {
		t.Errorf("a close, quick second tap was not moved onto the first: %v %v", x, y)
	}
	// far away, or much later: a different click
	if x, _ := s.snap(0.7, 0.5, t0.Add(400*time.Millisecond)); x != 0.7 {
		t.Error("a click far away was moved")
	}
	if x, _ := s.snap(0.705, 0.5, t0.Add(400*time.Millisecond+2*time.Second)); x != 0.705 {
		t.Error("a click long after the last was moved")
	}
}
