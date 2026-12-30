#[link(wasm_import_module = "aphel")]
unsafe extern "C" {
    fn host_call(name: *const u8, name_len: usize, input: *const u8, input_len: usize) -> u64;
}

#[unsafe(no_mangle)]
extern "C" fn aphel_alloc(length: usize) -> *mut u8 {
    Box::into_raw(vec![0u8; length].into_boxed_slice()) as *mut u8
}

unsafe fn unpack(packed: u64) -> Vec<u8> {
    let length = (packed & 0xffff_ffff) as usize;
    unsafe { Vec::from_raw_parts((packed >> 32) as usize as *mut u8, length, length) }
}

fn pack(bytes: Vec<u8>) -> u64 {
    let bytes = bytes.into_boxed_slice();
    let length = bytes.len() as u64;
    ((Box::into_raw(bytes) as *mut u8 as usize as u64) << 32) | length
}

#[unsafe(no_mangle)]
extern "C" fn aphel_call(name: u64, input: u64) -> u64 {
    let (name, input) = unsafe { (unpack(name), unpack(input)) };
    match name.as_slice() {
        b"echo" => pack([b"{\"ok\":", input.as_slice(), b"}"].concat()),
        b"forward" => unsafe { host_call(b"save".as_ptr(), 4, input.as_ptr(), input.len()) },
        b"spin" => loop {
            std::hint::spin_loop();
        },
        b"grow" => {
            let mut kept = Vec::new();
            loop {
                kept.push(vec![1u8; 1 << 20]);
            }
        }
        b"garbage" => pack(b"not json".to_vec()),
        _ => (0xffff_fff0u64 << 32) | 64,
    }
}
