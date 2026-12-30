# minijinja-go v3.1.0

Copy of github.com/mitsuhiko/minijinja/minijinja-go/v3 v3.1.0 (Apache-2.0), without its tests, with one change in `state.go`: an undefined value passed to a macro argument falls back to the default of that argument, like in the Rust engine. Remove this copy when upstream has the change.
