use std::sync::OnceLock;

use chrono::{DateTime, NaiveDate, Utc};
use openssl::hash::MessageDigest;
use openssl::nid::Nid;
use openssl::pkcs12::Pkcs12;
use openssl::pkey::{PKey, Private};
use openssl::x509::{X509, X509NameRef};

use aphel_kernel::errors::AppError;

use crate::identity::Profile;

pub(crate) const WRONG_PASSWORD: &str = "certificate_wrong_password";
pub(crate) const INVALID_FILE: &str = "certificate_invalid_file";

const UNIDENTIFIED_KIND: &str = "x509";

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct CertificateInfo {
    pub(crate) holder_name: String,
    pub(crate) holder_document: Option<String>,
    pub(crate) kind: String,
    pub(crate) identifier: Option<String>,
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

fn info(certificate: &X509, profiles: &[Profile]) -> Result<CertificateInfo, AppError> {
    let der = certificate
        .to_der()
        .map_err(|_| invalid("certificado ilegível"))?;
    let common_name = entry(certificate.subject_name(), Nid::COMMONNAME).unwrap_or_default();
    let identified = profiles
        .iter()
        .find_map(|profile| profile.holder.text(&der).map(|holder| (profile, holder)));
    let profile = identified.as_ref().map(|(profile, _)| *profile);
    let holder_name = match common_name.rsplit_once(':') {
        Some((name, suffix))
            if profile.is_some_and(|profile| profile.strip_common_name_number)
                && suffix.chars().all(|c| c.is_ascii_digit()) =>
        {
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
        kind: profile.map_or_else(
            || UNIDENTIFIED_KIND.to_owned(),
            |profile| profile.kind.clone(),
        ),
        identifier: profile.map(|profile| profile.identifier.clone()),
        responsible_name: profile
            .and_then(|profile| profile.responsible_name.as_ref())
            .and_then(|field| field.text(&der)),
        responsible_document: profile
            .and_then(|profile| profile.responsible_document.as_ref())
            .and_then(|field| field.text(&der)),
        responsible_birth: profile
            .and_then(|profile| profile.responsible_birth.as_ref())
            .and_then(|field| field.date(&der)),
        holder_document: identified.map(|(_, holder)| holder),
        issuer: entry(certificate.issuer_name(), Nid::COMMONNAME).unwrap_or_default(),
        serial,
        not_before: time(certificate.not_before())?,
        not_after: time(certificate.not_after())?,
        fingerprint,
    })
}

pub(crate) fn open(bytes: &[u8], password: &str, profiles: &[Profile]) -> Result<Opened, AppError> {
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
        info: info(&leaf, profiles)?,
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
