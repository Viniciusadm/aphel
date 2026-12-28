package wasm

import "crypto/rand"

type randomSource struct{}

func (randomSource) Read(buffer []byte) (int, error) { return rand.Read(buffer) }
