use std::sync::LazyLock;

use ammonia::Builder;
use pulldown_cmark::{Event, Options, Parser, Tag, html};

static SANITIZER: LazyLock<Builder<'static>> = LazyLock::new(|| {
    let mut builder = Builder::default();
    builder.add_generic_attributes(["id"]);
    builder
});

fn markdown(text: &str, namespace: &str) -> String {
    let mut index = 0;
    let events = Parser::new_ext(text, Options::all()).map(|event| match event {
        Event::Start(Tag::Heading {
            level,
            id,
            classes,
            attrs,
        }) => {
            index += 1;
            let id = match namespace {
                "" => id,
                namespace => Some(format!("{namespace}-heading-{index}").into()),
            };
            Event::Start(Tag::Heading {
                level,
                id,
                classes,
                attrs,
            })
        }
        event => event,
    });
    let mut output = String::new();
    html::push_html(&mut output, events);
    SANITIZER.clean(&output).to_string()
}

#[unsafe(no_mangle)]
extern "C" fn reserve(length: usize) -> *mut u8 {
    Box::into_raw(vec![0u8; length].into_boxed_slice()) as *mut u8
}

#[unsafe(no_mangle)]
unsafe extern "C" fn release(pointer: *mut u8, length: usize) {
    drop(unsafe { take(pointer, length) });
}

unsafe fn take(pointer: *mut u8, length: usize) -> Vec<u8> {
    unsafe { Vec::from_raw_parts(pointer, length, length) }
}

#[unsafe(no_mangle)]
unsafe extern "C" fn render(input: *mut u8, length: usize, namespace_length: usize) -> u64 {
    let input = unsafe { take(input, length) };
    let input = String::from_utf8_lossy(&input);
    let (namespace, text) = input.split_at(namespace_length);
    let output = markdown(text, namespace).into_bytes().into_boxed_slice();
    let length = output.len() as u64;
    ((Box::into_raw(output) as *mut u8 as usize as u64) << 32) | length
}
