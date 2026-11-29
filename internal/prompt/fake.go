package prompt

import (
	"context"
	"sync"
)

// Answer is one scripted reply of Fake. Block keeps the dialog open until it is closed.
type Answer struct {
	Password string
	Err      error
	Block    <-chan struct{}
}

// Fake is a scripted Prompter for tests. It replies in call order.
type Fake struct {
	mu      sync.Mutex
	answers []Answer
	calls   []Request
}

// NewFake returns a Fake that replies with answers in order and then with ErrCanceled.
func NewFake(answers ...Answer) *Fake {
	return &Fake{answers: answers}
}

// Password records r and returns the next scripted answer.
func (f *Fake) Password(ctx context.Context, r Request) (string, error) {
	f.mu.Lock()
	i := len(f.calls)
	f.calls = append(f.calls, r)
	var a Answer
	ok := i < len(f.answers)
	if ok {
		a = f.answers[i]
	}
	f.mu.Unlock()

	if !ok {
		return "", ErrCanceled
	}
	if a.Block != nil {
		select {
		case <-a.Block:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if a.Err != nil {
		return "", a.Err
	}
	return a.Password, nil
}

// Calls returns a copy of the requests received so far.
func (f *Fake) Calls() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.calls...)
}
