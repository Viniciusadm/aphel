# ledongthuc/pdf v0.0.0-20261209143936-5d80f2d4399e

Copy of github.com/ledongthuc/pdf (BSD-3-Clause), without its tests, with one change: the stream filters moved from `read.go` to `filter.go`, which adds LZW, hexadecimal and run length streams and every predictor, instead of panicking on them. Remove this copy when upstream reads them.
