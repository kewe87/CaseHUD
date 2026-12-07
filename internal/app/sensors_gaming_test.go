package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeGamingLine struct {
	mu   sync.Mutex
	sent []bool
	err  error
	done chan struct{}
	stop int
}

func (f *fakeGamingLine) Notice(active bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, active)
	if f.stop > 0 && len(f.sent) >= f.stop {
		close(f.done)
		f.stop = 0
	}
	return f.err
}

func TestGamingNoticeIsSentWhileGamingAndOnceAtTheEnd(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	gaming := func(time.Time) bool {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return calls >= 3 && calls <= 4 // idle, idle, game, game, idle, idle...
	}
	line := &fakeGamingLine{done: make(chan struct{}), stop: 3}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	end := make(chan struct{})
	go func() { notifyGaming(ctx, gaming, time.Now, time.Millisecond, line); close(end) }()
	select {
	case <-line.done:
	case <-time.After(5 * time.Second):
		t.Fatal("no notices")
	}
	time.Sleep(30 * time.Millisecond) // later passes are idle and must send nothing
	cancel()
	<-end
	line.mu.Lock()
	defer line.mu.Unlock()
	want := []bool{true, true, false}
	if len(line.sent) != len(want) {
		t.Fatalf("sent %v, want %v", line.sent, want)
	}
	for i := range want {
		if line.sent[i] != want[i] {
			t.Fatalf("sent %v, want %v", line.sent, want)
		}
	}
}

func TestNoNoticeWithoutAGame(t *testing.T) {
	line := &fakeGamingLine{}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	notifyGaming(ctx, func(time.Time) bool { return false }, time.Now, time.Millisecond, line)
	if len(line.sent) != 0 {
		t.Fatalf("sent %v", line.sent)
	}
}

func TestAFailingLineDoesNotStopTheNotice(t *testing.T) {
	line := &fakeGamingLine{err: errors.New("no pipe")}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	notifyGaming(ctx, func(time.Time) bool { return true }, time.Now, time.Millisecond, line)
	if len(line.sent) < 2 {
		t.Fatalf("sent %v", line.sent)
	}
}
