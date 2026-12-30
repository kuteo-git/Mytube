package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestEveryTurnHasOneClipOfEachFeedAndNoClipComesTwice(t *testing.T) {
	queues := map[string][]string{}
	for _, name := range []string{"tiktok", "today", "new"} {
		for i := range 60 {
			queues[name] = append(queues[name], fmt.Sprint(name, i))
		}
	}
	for i := range 30 {
		queues["today"][i] = fmt.Sprint("shared", i)
		queues["new"][59-i] = fmt.Sprint("shared", i)
	}
	ids, sources := turns(queues, 40, rand.New(rand.NewPCG(1, 2)))
	if len(ids) != 120 || len(sources) != 120 {
		t.Fatalf("%d clips, %d sources", len(ids), len(sources))
	}
	seen, first := map[string]bool{}, map[string]int{}
	last := map[string]int{"tiktok": -1, "today": -1, "new": -1}
	for i := 0; i < len(ids); i += 3 {
		turn := slices.Sorted(slices.Values(sources[i : i+3]))
		if !slices.Equal(turn, []string{"new", "tiktok", "today"}) {
			t.Fatalf("turn %d is of %v", i/3, turn)
		}
		first[sources[i]]++
		for j := i; j < i+3; j++ {
			at := slices.Index(queues[sources[j]], ids[j])
			if seen[ids[j]] || at <= last[sources[j]] {
				t.Fatalf("%s of %s twice, or out of its feed's order", ids[j], sources[j])
			}
			seen[ids[j]], last[sources[j]] = true, at
		}
	}
	for name, n := range first {
		if n < 5 {
			t.Fatalf("%s opens only %d turns of 40", name, n)
		}
	}
}

func TestTheShortestFeedEndsTheComparison(t *testing.T) {
	ids, _ := turns(map[string][]string{"tiktok": {"a"}, "today": {"b", "c"}, "new": {"d", "e"}}, 9, rand.New(rand.NewPCG(1, 2)))
	if len(ids) != 3 {
		t.Fatalf("%v", ids)
	}
}
