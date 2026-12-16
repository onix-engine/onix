package ecs

import (
	"slices"
	"testing"
)

func TestMessageReaderReturnAndPanicRetainUnreadMessages(t *testing.T) {
	for _, stop := range []string{"return", "panic"} {
		t.Run(stop, func(t *testing.T) {
			world := NewWorld()
			world.WriteMessage(1)
			world.WriteMessage(2)
			world.AdvanceMessages()
			world.WriteMessage(3)
			var reader MessageReader[int]
			consume := func() {
				for message := range reader.All(world) {
					if *message == 2 {
						if stop == "panic" {
							panic("stop")
						}
						return
					}
				}
			}
			func() {
				var expected any
				if stop == "panic" {
					expected = "stop"
				}
				defer func() {
					if value := recover(); value != expected {
						t.Fatalf("unexpected panic: %v", value)
					}
				}()
				consume()
			}()
			if got := reader.ReadInto(world, nil); !slices.Equal(got, []int{3}) {
				t.Fatalf("unread messages after %s = %v", stop, got)
			}
		})
	}
}

func TestMessageReaderDiscardIsLocalAndPreservesLaterWrites(t *testing.T) {
	world := NewWorld()
	world.WriteMessage(1)
	world.AdvanceMessages()
	world.WriteMessage(2)
	var reader, observer MessageReader[int]
	sequence := reader.All(world)
	version := world.MutationVersion()
	reader.Discard(world)
	if world.MutationVersion() != version {
		t.Fatal("discard changed the world")
	}
	world.WriteMessage(3)
	var messages []int
	for message := range sequence {
		messages = append(messages, *message)
	}
	if !slices.Equal(messages, []int{3}) {
		t.Fatalf("messages after discard = %v", messages)
	}
	if got := observer.ReadInto(world, nil); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("discard affected another reader: %v", got)
	}
	world.AdvanceMessages()
	world.AdvanceMessages()
	world.WriteMessage(4)
	reader.Discard(world)
	world.WriteMessage(5)
	if got := reader.ReadInto(world, nil); !slices.Equal(got, []int{5}) {
		t.Fatalf("messages after expiry and discard = %v", got)
	}
}

func TestMessageReaderAllBorrowsMessagesAcrossConsumers(t *testing.T) {
	world := NewWorld()
	world.WriteMessage(1)
	world.AdvanceMessages()
	world.WriteMessage(2)
	version := world.MutationVersion()
	var first, second MessageReader[int]
	for message := range first.All(world) {
		*message += 10
	}
	if got := second.ReadInto(world, nil); !slices.Equal(got, []int{11, 12}) {
		t.Fatalf("borrowed writes were copied: %v", got)
	}
	if world.MutationVersion() != version {
		t.Fatal("message consumption changed the world")
	}
}

func TestMessageReaderAllSkipsExpiredFrames(t *testing.T) {
	world := NewWorld()
	world.WriteMessage(1)
	world.AdvanceMessages()
	world.WriteMessage(2)
	world.AdvanceMessages()
	world.WriteMessage(3)
	var reader MessageReader[int]
	var values []int
	for value := range reader.All(world) {
		values = append(values, *value)
	}
	if !slices.Equal(values, []int{2, 3}) {
		t.Fatalf("expired reader messages = %v", values)
	}
	world.AdvanceMessages()
	world.AdvanceMessages()
	for value := range reader.All(world) {
		t.Fatalf("expired message retained: %v", *value)
	}
	if reader.cursor != 3 {
		t.Fatalf("expired reader cursor = %v, want 3", reader.cursor)
	}
}

func TestMessageReaderAllIncludesWritesDuringIteration(t *testing.T) {
	for _, previousFrame := range []bool{false, true} {
		world := NewWorld()
		world.WriteMessage(1)
		if previousFrame {
			world.AdvanceMessages()
		}
		var reader MessageReader[int]
		var values []int
		for value := range reader.All(world) {
			values = append(values, *value)
			if *value == 1 {
				for next := 2; next <= 100; next++ {
					world.WriteMessage(next)
				}
			}
		}
		if len(values) != 100 {
			t.Fatalf("iteration lost writes: previousFrame=%v count=%d", previousFrame, len(values))
		}
		for index, value := range values {
			if value != index+1 {
				t.Fatalf("iteration order: previousFrame=%v values=%v", previousFrame, values)
			}
		}
		if got := reader.ReadInto(world, nil); len(got) != 0 {
			t.Fatalf("iteration duplicated writes: %v", got)
		}
	}
}

func TestMessageReaderAllAndDiscardDoNotAllocateAfterWarmup(t *testing.T) {
	world := NewWorld()
	world.WriteMessage(1)
	world.AdvanceMessages()
	world.WriteMessage(2)
	consume := func() {
		var reader MessageReader[int]
		total := 0
		for message := range reader.All(world) {
			total += *message
		}
		if total != 3 {
			panic("unexpected messages")
		}
		reader.Discard(world)
	}
	if allocations := testing.AllocsPerRun(100, consume); allocations != 0 {
		t.Fatalf("stack-local message reader allocated %v times", allocations)
	}
}

func TestMessageReadsBeforeFirstWrite(t *testing.T) {
	w := NewWorld()
	var reader MessageReader[int]
	dst := make([]int, 1)
	empty := reader.ReadInto(w, dst)
	if len(empty) != 0 || cap(empty) != cap(dst) {
		t.Fatal("empty read lost reusable storage")
	}
	reader.Discard(w)
	for range reader.All(w) {
		t.Fatal("unexpected message")
	}
	w.AdvanceMessages()
	if w.messages != nil {
		t.Fatal("empty reads created the message registry")
	}
	w.WriteMessage(42)
	if got := reader.ReadInto(w, empty); !slices.Equal(got, []int{42}) || dst[0] != 42 {
		t.Fatalf("first read = %v", got)
	}
}

func TestMessageScratchBeforeFirstMessage(t *testing.T) {
	w := NewWorld()
	scratch := w.MessageScratch[testLocalTag, int]()
	scratch.Values = append(scratch.Values, 7)
	var reader MessageReader[int]
	reader.Discard(w)
	if len(w.messages) != 1 {
		t.Fatal("discard added a buffer to the scratch registry")
	}
	w.WriteMessage(42)
	if got := reader.ReadInto(w, nil); !slices.Equal(got, []int{42}) || scratch.Values[0] != 7 {
		t.Fatal("message and scratch storage overlap")
	}
}
