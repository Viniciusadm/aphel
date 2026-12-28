package site

import (
	"context"
	"sync"
)

type memory struct {
	lock       sync.Mutex
	appearance *publishedLook
	looked     bool
	resolved   object
}

type memoryKey struct{}

func remembering(ctx context.Context) context.Context {
	return context.WithValue(ctx, memoryKey{}, new(memory))
}

func memoryOf(ctx context.Context) *memory {
	if known, present := ctx.Value(memoryKey{}).(*memory); present {
		return known
	}
	return new(memory)
}
