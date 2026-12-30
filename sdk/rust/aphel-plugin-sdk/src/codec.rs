use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Deserializer, Serialize, Serializer};

use crate::bindings::aphel::plugin::types::PluginError;

#[cfg(target_arch = "wasm32")]
#[link(wasm_import_module = "aphel")]
unsafe extern "C" {
    fn host_call(name: *const u8, name_len: usize, input: *const u8, input_len: usize) -> u64;
}

#[cfg(not(target_arch = "wasm32"))]
unsafe fn host_call(_: *const u8, _: usize, _: *const u8, _: usize) -> u64 {
    panic!("the Aphel host is only available inside the server")
}

pub struct Bytes<'a>(pub &'a [u8]);

impl Serialize for Bytes<'_> {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_str(&STANDARD.encode(self.0))
    }
}

pub struct OwnedBytes(pub Vec<u8>);

impl<'de> Deserialize<'de> for OwnedBytes {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let text = String::deserialize(deserializer)?;
        STANDARD
            .decode(text)
            .map(Self)
            .map_err(serde::de::Error::custom)
    }
}

pub mod bytes {
    use super::*;
    pub fn serialize<S: Serializer>(value: &[u8], serializer: S) -> Result<S::Ok, S::Error> {
        Bytes(value).serialize(serializer)
    }
    pub fn deserialize<'de, D: Deserializer<'de>>(deserializer: D) -> Result<Vec<u8>, D::Error> {
        OwnedBytes::deserialize(deserializer).map(|value| value.0)
    }
}

pub mod optional_bytes {
    use super::*;
    pub fn serialize<S: Serializer>(
        value: &Option<Vec<u8>>,
        serializer: S,
    ) -> Result<S::Ok, S::Error> {
        value.as_deref().map(Bytes).serialize(serializer)
    }
    pub fn deserialize<'de, D: Deserializer<'de>>(
        deserializer: D,
    ) -> Result<Option<Vec<u8>>, D::Error> {
        Ok(Option::<OwnedBytes>::deserialize(deserializer)?.map(|value| value.0))
    }
}

pub mod list_of_bytes {
    use super::*;
    pub fn serialize<S: Serializer>(value: &[Vec<u8>], serializer: S) -> Result<S::Ok, S::Error> {
        serializer.collect_seq(value.iter().map(|item| Bytes(item)))
    }
    pub fn deserialize<'de, D: Deserializer<'de>>(
        deserializer: D,
    ) -> Result<Vec<Vec<u8>>, D::Error> {
        Ok(Vec::<OwnedBytes>::deserialize(deserializer)?
            .into_iter()
            .map(|value| value.0)
            .collect())
    }
}

#[derive(Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
enum Reply<T> {
    Ok(T),
    Err(PluginError),
}

fn failure(message: String) -> PluginError {
    PluginError {
        code: "plugin_protocol_error".to_owned(),
        message,
        status: None,
        fields: Vec::new(),
    }
}

fn pack(bytes: Vec<u8>) -> u64 {
    let bytes = bytes.into_boxed_slice();
    let length = bytes.len() as u64;
    let pointer = Box::into_raw(bytes) as *mut u8 as usize as u64;
    (pointer << 32) | length
}

unsafe fn unpack(packed: u64) -> Vec<u8> {
    let pointer = (packed >> 32) as usize as *mut u8;
    let length = (packed & 0xffff_ffff) as usize;
    unsafe { Vec::from_raw_parts(pointer, length, length) }
}

#[unsafe(no_mangle)]
extern "C" fn aphel_alloc(length: usize) -> *mut u8 {
    Box::into_raw(vec![0u8; length].into_boxed_slice()) as *mut u8
}

pub fn fallible<I: Serialize, O: DeserializeOwned>(
    name: &str,
    input: &I,
) -> Result<O, PluginError> {
    let input = serde_json::to_vec(input).map_err(|error| failure(error.to_string()))?;
    let reply = unsafe {
        unpack(host_call(
            name.as_ptr(),
            name.len(),
            input.as_ptr(),
            input.len(),
        ))
    };
    match serde_json::from_slice(&reply).map_err(|error| failure(format!("{name}: {error}")))? {
        Reply::Ok(value) => Ok(value),
        Reply::Err(error) => Err(error),
    }
}

pub fn infallible<I: Serialize, O: DeserializeOwned>(name: &str, input: &I) -> O {
    fallible(name, input).unwrap_or_else(|error| panic!("{name}: {}", error.message))
}

fn encode<T: Serialize>(reply: &Reply<T>) -> Vec<u8> {
    serde_json::to_vec(reply).expect("plugin replies are plain JSON")
}

pub fn serve<I: DeserializeOwned, O: Serialize>(
    input: &[u8],
    run: impl FnOnce(I) -> Result<O, PluginError>,
) -> Vec<u8> {
    match serde_json::from_slice(input) {
        Err(error) => encode::<()>(&Reply::Err(failure(error.to_string()))),
        Ok(input) => match run(input) {
            Ok(value) => encode(&Reply::Ok(value)),
            Err(error) => encode::<()>(&Reply::Err(error)),
        },
    }
}

pub fn unknown_export(name: &str) -> Vec<u8> {
    encode::<()>(&Reply::Err(failure(format!("unknown export {name}"))))
}

pub unsafe fn enter(run: fn(&str, &[u8]) -> Vec<u8>, name: u64, input: u64) -> u64 {
    let (name, input) = unsafe { (unpack(name), unpack(input)) };
    pack(run(&String::from_utf8_lossy(&name), &input))
}
