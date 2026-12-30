package storage

import (
	"bytes"
	"context"
	"io"
	"strings"
	"time"

	"aphel/clock"
	"aphel/fault"
)

const probeTime = 20 * time.Second

func Probe(ctx context.Context, settings Settings, secret *string) error {
	ctx, cancel := context.WithTimeout(ctx, probeTime)
	defer cancel()
	tested, err := New(settings, secret)
	if err == nil {
		err = roundTrip(ctx, tested)
	}
	if ctx.Err() != nil {
		return fault.New(fault.Unavailable, "", "the storage did not answer in time")
	}
	return err
}

func roundTrip(ctx context.Context, tested Storage) error {
	key := "system/probe/" + strings.ReplaceAll(clock.NewID(), "-", "")
	written := []byte("aphel storage probe")
	if err := tested.Put(ctx, key, bytes.NewReader(written), int64(len(written))); err != nil {
		return err
	}
	content, err := tested.Open(ctx, key)
	if err != nil {
		return err
	}
	defer content.Close()
	read, err := io.ReadAll(content)
	if err != nil {
		return failed(err)
	}
	if err := tested.Delete(ctx, key); err != nil {
		return err
	}
	if !bytes.Equal(read, written) {
		return fault.New(fault.Internal, "", "the stored object did not match what was written")
	}
	return nil
}
