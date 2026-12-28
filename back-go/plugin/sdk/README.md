# Plugin SDK bridge

Changes that make `sdk/rust/aphel-plugin-sdk` produce plugins for the Go runtime. They are applied when the plugins move to Go; until then the SDK keeps producing components for the Rust server.

1. `python3 bindings.py wit/plugin.wit src/bindings.rs` generates the host functions and exports from the WIT.
2. Copy `codec.rs` to `src/codec.rs`.
3. Apply `sdk.patch`.

Plugins are then built for `wasm32-wasip1`. Their own code does not change.
