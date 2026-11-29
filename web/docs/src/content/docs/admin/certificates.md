---
title: Digital certificates
description: Keep the A1 certificates of companies and people in an encrypted vault, get notices before they expire and let modules and plugins sign with them, each use recorded.
sidebar:
  order: 11
---

The `certificates` module keeps the A1 digital certificates (PKCS#12, `.pfx` or `.p12`) of companies and people, the ones Brazilian e-CNPJ and e-CPF certificates come in. It is the single place for them: the electronic signature with A1 and the tax services ask it to sign instead of keeping their own copies.

## Send a certificate

On the page of the company or person, the **Certificado digital** section has **Enviar certificado**. Choose the file and type its password.

- Only the password typed opens the file. Aphel never tries other passwords or a default one.
- The holder document inside the certificate must be the document of the record. A plugin teaches Aphel how to read it: with **Identificação brasileira** (`br_identity`, installed by the accounting firm blueprint) the CNPJ of an e-CNPJ and the CPF of an e-CPF are compared with the record's CNPJ or CPF field. Without such a plugin no certificate is accepted. A certificate of another company is refused, and so is an expired one.
- The private key goes to the encrypted vault (`APP_ENCRYPTION_KEY`) and never comes back through the API. The password is not kept.
- Aphel reads the holder, the responsible person of an e-CNPJ (name, CPF and birth date), the certificate authority, the serial number and the validity. Sending another certificate replaces the record's one.

Sending and removing need `certificates.manage` (administrators); seeing needs `certificates.view` (administrators and managers). **Certificados digitais** in the main menu lists every certificate with the name, document, responsible person, expiry date and days left, sortable by column and searchable. Counters filter by expiry: expired, under 30 days, 30 to 60 days, over 60 days, and **Empresas sem certificado** lists the companies that have none.

## Expiry

Every day at 7:00 the module publishes `certificate.expiring` when 30, 15, 7 or 1 day is left, and `certificate.expired` on the day it expires, once each, on the company or person. Automations use them as the triggers **Certificado digital perto de vencer** and **Certificado digital vencido**, for instance to open a task for the person responsible or to email the client. **Certificado digital trocado** (`certificate.replaced`) follows a new certificate.

## Signing with a record's certificate

Modules and plugins sign with the operation `certificates.sign` (`{ record_type, record_id, algorithm?, data_base64, purpose? }`, RSA PKCS#1 with SHA-256 or SHA-512, up to 1 MB), which answers the signature and the certificate chain. It needs `certificates.use`; a plugin asks for it in its permissions and the administrator grants it on install. Every use publishes `certificate.used` with the purpose, kept in the audit. `certificates.info` gives the certificate without the key. A plugin that declares the origins in `[http] certificate_origins` can also present a record's certificate as its TLS client certificate to a government service (the SERPRO plugin authenticates the Integra Contador with the firm's e-CNPJ this way); the key never reaches the plugin and each use is recorded the same way.
