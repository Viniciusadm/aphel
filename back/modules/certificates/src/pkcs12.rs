use std::sync::OnceLock;

use chrono::{DateTime, NaiveDate, Utc};
use openssl::hash::MessageDigest;
use openssl::nid::Nid;
use openssl::pkcs12::Pkcs12;
use openssl::pkey::{PKey, Private};
use openssl::x509::{X509, X509NameRef};

use aphel_kernel::errors::AppError;

pub(crate) const WRONG_PASSWORD: &str = "certificate_wrong_password";
pub(crate) const INVALID_FILE: &str = "certificate_invalid_file";

const OID_CPF_HOLDER: &[u8] = &[0x06, 0x05, 0x60, 0x4C, 0x01, 0x03, 0x01];
const OID_RESPONSIBLE_NAME: &[u8] = &[0x06, 0x05, 0x60, 0x4C, 0x01, 0x03, 0x02];
const OID_CNPJ: &[u8] = &[0x06, 0x05, 0x60, 0x4C, 0x01, 0x03, 0x03];
const OID_RESPONSIBLE: &[u8] = &[0x06, 0x05, 0x60, 0x4C, 0x01, 0x03, 0x04];

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct CertificateInfo {
    pub(crate) holder_name: String,
    pub(crate) holder_document: Option<String>,
    pub(crate) kind: &'static str,
    pub(crate) responsible_name: Option<String>,
    pub(crate) responsible_document: Option<String>,
    pub(crate) responsible_birth: Option<NaiveDate>,
    pub(crate) issuer: String,
    pub(crate) serial: String,
    pub(crate) not_before: DateTime<Utc>,
    pub(crate) not_after: DateTime<Utc>,
    pub(crate) fingerprint: String,
}

pub(crate) struct Opened {
    pub(crate) key_pem: String,
    pub(crate) chain: Vec<Vec<u8>>,
    pub(crate) info: CertificateInfo,
}

fn invalid(message: &str) -> AppError {
    AppError::validation_code(INVALID_FILE, message)
}

fn load_legacy() {
    static LEGACY: OnceLock<Option<openssl::provider::Provider>> = OnceLock::new();
    LEGACY.get_or_init(|| {
        let _ = openssl::provider::Provider::try_load(None, "default", true);
        openssl::provider::Provider::try_load(None, "legacy", true).ok()
    });
}

fn parse(bytes: &[u8], password: &str) -> Result<openssl::pkcs12::ParsedPkcs12_2, AppError> {
    let archive = Pkcs12::from_der(bytes)
        .map_err(|_| invalid("o arquivo não é um certificado A1 (.pfx ou .p12)"))?;
    match archive.parse2(password) {
        Ok(parsed) => Ok(parsed),
        Err(_) => {
            load_legacy();
            let archive = Pkcs12::from_der(bytes)
                .map_err(|_| invalid("o arquivo não é um certificado A1 (.pfx ou .p12)"))?;
            archive.parse2(password).map_err(|_| {
                AppError::validation_code(
                    WRONG_PASSWORD,
                    "a senha não abre este certificado; confira a senha do arquivo",
                )
            })
        }
    }
}

fn read_length(der: &[u8], at: usize) -> Option<(usize, usize)> {
    let first = *der.get(at)?;
    if first & 0x80 == 0 {
        return Some((usize::from(first), 1));
    }
    let count = usize::from(first & 0x7F);
    if count == 0 || count > 4 {
        return None;
    }
    let mut length = 0usize;
    for index in 0..count {
        length = (length << 8) | usize::from(*der.get(at + 1 + index)?);
    }
    Some((length, 1 + count))
}

fn other_name(der: &[u8], oid: &[u8]) -> Option<String> {
    let start = der.windows(oid.len()).position(|window| window == oid)? + oid.len();
    let mut at = start;
    if *der.get(at)? == 0xA0 {
        let (_, size) = read_length(der, at + 1)?;
        at += 1 + size;
    }
    let tag = *der.get(at)?;
    if !matches!(tag, 0x04 | 0x0C | 0x13 | 0x16) {
        return None;
    }
    let (length, size) = read_length(der, at + 1)?;
    let value = der.get(at + 1 + size..at + 1 + size + length)?;
    let text: String = value.iter().map(|byte| char::from(*byte)).collect();
    let text = text.trim().to_owned();
    (!text.is_empty()).then_some(text)
}

fn digits(value: &str) -> String {
    value.chars().filter(char::is_ascii_digit).collect()
}

fn entry(name: &X509NameRef, nid: Nid) -> Option<String> {
    name.entries_by_nid(nid)
        .next()
        .and_then(|entry| entry.data().to_string().ok())
}

fn time(value: &openssl::asn1::Asn1TimeRef) -> Result<DateTime<Utc>, AppError> {
    let epoch = openssl::asn1::Asn1Time::from_unix(0)
        .map_err(|_| invalid("data inválida no certificado"))?;
    let diff = epoch
        .diff(value)
        .map_err(|_| invalid("data inválida no certificado"))?;
    let seconds = i64::from(diff.days) * 86_400 + i64::from(diff.secs);
    DateTime::from_timestamp(seconds, 0).ok_or_else(|| invalid("data inválida no certificado"))
}

fn birth(value: &str) -> Option<NaiveDate> {
    let value = value.get(0..8)?;
    if value.chars().all(|c| c == '0') {
        return None;
    }
    NaiveDate::parse_from_str(value, "%d%m%Y").ok()
}

fn info(certificate: &X509) -> Result<CertificateInfo, AppError> {
    let der = certificate
        .to_der()
        .map_err(|_| invalid("certificado ilegível"))?;
    let common_name = entry(certificate.subject_name(), Nid::COMMONNAME).unwrap_or_default();
    let cnpj = other_name(&der, OID_CNPJ)
        .map(|value| digits(&value))
        .filter(|value| value.len() == 14);
    let (kind, holder_document, responsible_raw) = match cnpj {
        Some(cnpj) => ("e-cnpj", Some(cnpj), other_name(&der, OID_RESPONSIBLE)),
        None => {
            let raw = other_name(&der, OID_CPF_HOLDER);
            let cpf = raw
                .as_deref()
                .and_then(|value| value.get(8..19))
                .map(digits)
                .filter(|value| value.len() == 11);
            ("e-cpf", cpf, raw)
        }
    };
    let responsible_document = responsible_raw
        .as_deref()
        .and_then(|value| value.get(8..19))
        .map(digits)
        .filter(|value| value.len() == 11 && value.chars().any(|c| c != '0'));
    let holder_name = match common_name.rsplit_once(':') {
        Some((name, suffix)) if suffix.chars().all(|c| c.is_ascii_digit()) => {
            name.trim().to_owned()
        }
        _ => common_name.trim().to_owned(),
    };
    let fingerprint = certificate
        .digest(MessageDigest::sha256())
        .map_err(|_| invalid("certificado ilegível"))?
        .iter()
        .map(|byte| format!("{byte:02x}"))
        .collect();
    let serial = certificate
        .serial_number()
        .to_bn()
        .and_then(|number| number.to_hex_str().map(|text| text.to_string()))
        .unwrap_or_default();
    Ok(CertificateInfo {
        holder_name,
        holder_document,
        kind,
        responsible_name: if kind == "e-cnpj" {
            other_name(&der, OID_RESPONSIBLE_NAME)
        } else {
            None
        },
        responsible_document: if kind == "e-cnpj" {
            responsible_document
        } else {
            None
        },
        responsible_birth: responsible_raw.as_deref().and_then(birth),
        issuer: entry(certificate.issuer_name(), Nid::COMMONNAME).unwrap_or_default(),
        serial,
        not_before: time(certificate.not_before())?,
        not_after: time(certificate.not_after())?,
        fingerprint,
    })
}

pub(crate) fn open(bytes: &[u8], password: &str) -> Result<Opened, AppError> {
    let parsed = parse(bytes, password)?;
    let key: PKey<Private> = parsed
        .pkey
        .ok_or_else(|| invalid("o certificado não tem a chave privada"))?;
    let leaf = parsed
        .cert
        .ok_or_else(|| invalid("o arquivo não tem o certificado"))?;
    if !leaf
        .public_key()
        .map_err(|_| invalid("certificado ilegível"))?
        .public_eq(&key)
    {
        return Err(invalid("a chave privada não corresponde ao certificado"));
    }
    let mut chain = vec![leaf.to_der().map_err(|_| invalid("certificado ilegível"))?];
    if let Some(extra) = parsed.ca {
        for certificate in extra {
            chain.push(
                certificate
                    .to_der()
                    .map_err(|_| invalid("certificado ilegível"))?,
            );
        }
    }
    let key_pem = String::from_utf8(
        key.private_key_to_pem_pkcs8()
            .map_err(|_| invalid("chave privada ilegível"))?,
    )
    .map_err(|_| invalid("chave privada ilegível"))?;
    Ok(Opened {
        key_pem,
        chain,
        info: info(&leaf)?,
    })
}

pub(crate) fn sign(key_pem: &str, algorithm: &str, data: &[u8]) -> Result<Vec<u8>, AppError> {
    let invalid_algorithm = || {
        AppError::validation_code(
            "certificate_invalid_algorithm",
            "use rsa_pkcs1_sha256 or rsa_pkcs1_sha512",
        )
    };
    let digest = match algorithm {
        "rsa_pkcs1_sha256" => MessageDigest::sha256(),
        "rsa_pkcs1_sha512" => MessageDigest::sha512(),
        _ => return Err(invalid_algorithm()),
    };
    let key = PKey::private_key_from_pem(key_pem.as_bytes())
        .map_err(|_| AppError::Internal("stored certificate key is unreadable".to_owned()))?;
    let mut signer = openssl::sign::Signer::new(digest, &key)
        .map_err(|_| AppError::Internal("could not prepare the signature".to_owned()))?;
    signer
        .set_rsa_padding(openssl::rsa::Padding::PKCS1)
        .map_err(|_| invalid_algorithm())?;
    signer
        .update(data)
        .map_err(|_| AppError::Internal("could not sign".to_owned()))?;
    signer
        .sign_to_vec()
        .map_err(|_| AppError::Internal("could not sign".to_owned()))
}

/// Rebuilds a PKCS#12 file from the stored key and chain, with a random password.
pub(crate) fn build(key_pem: &str, chain: &[Vec<u8>]) -> Result<(Vec<u8>, String), AppError> {
    let broken = || AppError::Internal("stored certificate is unreadable".to_owned());
    let key = PKey::private_key_from_pem(key_pem.as_bytes()).map_err(|_| broken())?;
    let (leaf, rest) = chain.split_first().ok_or_else(broken)?;
    let leaf = X509::from_der(leaf).map_err(|_| broken())?;
    let mut cas = openssl::stack::Stack::new().map_err(|_| broken())?;
    for der in rest {
        cas.push(X509::from_der(der).map_err(|_| broken())?)
            .map_err(|_| broken())?;
    }
    let mut secret = [0u8; 24];
    openssl::rand::rand_bytes(&mut secret).map_err(|_| broken())?;
    let password: String = secret.iter().map(|byte| format!("{byte:02x}")).collect();
    let mut builder = Pkcs12::builder();
    builder.pkey(&key).cert(&leaf).ca(cas).name("certificate");
    let file = builder.build2(&password).map_err(|_| broken())?;
    Ok((file.to_der().map_err(|_| broken())?, password))
}

pub(crate) fn pem_chain(chain: &[Vec<u8>]) -> Result<String, AppError> {
    let mut out = String::new();
    for der in chain {
        let certificate = X509::from_der(der)
            .map_err(|_| AppError::Internal("stored certificate chain is invalid".to_owned()))?;
        let pem = certificate
            .to_pem()
            .map_err(|_| AppError::Internal("stored certificate chain is invalid".to_owned()))?;
        out.push_str(&String::from_utf8_lossy(&pem));
    }
    Ok(out)
}

#[cfg(test)]
mod tests {
    use super::*;
    use openssl::asn1::Asn1Time;
    use openssl::rsa::Rsa;
    use openssl::x509::X509NameBuilder;

    #[test]
    fn rebuilt_file_opens_with_its_password() {
        let key = PKey::from_rsa(Rsa::generate(2048).unwrap()).unwrap();
        let mut name = X509NameBuilder::new().unwrap();
        name.append_entry_by_nid(Nid::COMMONNAME, "EMPRESA TESTE LTDA:11444777000161")
            .unwrap();
        let name = name.build();
        let mut builder = X509::builder().unwrap();
        builder.set_version(2).unwrap();
        builder.set_subject_name(&name).unwrap();
        builder.set_issuer_name(&name).unwrap();
        builder.set_pubkey(&key).unwrap();
        builder
            .set_not_before(&Asn1Time::days_from_now(0).unwrap())
            .unwrap();
        builder
            .set_not_after(&Asn1Time::days_from_now(30).unwrap())
            .unwrap();
        builder.sign(&key, MessageDigest::sha256()).unwrap();
        let certificate = builder.build();
        let key_pem = String::from_utf8(key.private_key_to_pem_pkcs8().unwrap()).unwrap();
        let (file, password) = build(&key_pem, &[certificate.to_der().unwrap()]).unwrap();
        assert_eq!(password.len(), 48);
        let parsed = Pkcs12::from_der(&file).unwrap().parse2(&password).unwrap();
        assert_eq!(
            parsed.cert.unwrap().to_der().unwrap(),
            certificate.to_der().unwrap()
        );
        assert!(Pkcs12::from_der(&file).unwrap().parse2("wrong").is_err());
    }
}
