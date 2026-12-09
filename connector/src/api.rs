use std::time::Duration;

use anyhow::{Context, Result, anyhow};
use reqwest::multipart::{Form, Part};
use reqwest::{Client, Response, StatusCode};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};

#[derive(Debug, Clone, Deserialize)]
pub struct AgentConfig {
    pub connector_id: String,
    pub name: String,
    pub folders: Vec<Folder>,
    pub sources: Vec<Source>,
}

#[derive(Debug, Clone, Deserialize, PartialEq)]
pub struct Folder {
    pub id: String,
    pub path: String,
    pub include_subfolders: bool,
    pub extensions: Vec<String>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Source {
    pub key: String,
    pub kind: String,
}

#[derive(Debug, Clone, Deserialize)]
pub struct QueryRequest {
    pub id: String,
    pub source: String,
    pub query: String,
    pub statement: String,
    pub params: Value,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Received {
    #[serde(default)]
    pub id: Option<String>,
    pub status: String,
    #[serde(default)]
    pub message: Option<String>,
    #[serde(default)]
    pub move_to: Option<MoveTo>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct MoveTo {
    pub root: String,
    pub path: String,
}

#[derive(Debug, Serialize)]
struct FilingReport<'a> {
    #[serde(skip_serializing_if = "Option::is_none")]
    path: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<&'a str>,
}

#[derive(Debug, Serialize)]
struct Heartbeat<'a> {
    version: &'a str,
    host: &'a str,
    sources: &'a [String],
}

#[derive(Debug, Serialize)]
struct QueryAnswer {
    #[serde(skip_serializing_if = "Option::is_none")]
    rows: Option<Vec<Map<String, Value>>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

#[derive(Debug, Deserialize)]
struct Envelope<T> {
    data: T,
}

#[derive(Debug, Deserialize)]
struct ErrorEnvelope {
    error: ErrorBody,
}

#[derive(Debug, Deserialize)]
struct ErrorBody {
    code: String,
    message: String,
}

#[derive(Debug)]
pub enum UploadError {
    TooLarge,
    UnknownFolder,
    Other(anyhow::Error),
}

#[derive(Clone)]
pub struct Api {
    client: Client,
    base: String,
    token: String,
}

impl Api {
    pub fn new(url: &str, token: &str) -> Result<Self> {
        let client = Client::builder()
            .user_agent(concat!("aphel-connector/", env!("CARGO_PKG_VERSION")))
            .connect_timeout(Duration::from_secs(15))
            .build()
            .context("cannot create the HTTP client")?;
        Ok(Self {
            client,
            base: format!("{url}/api/v1/connectors/agent"),
            token: token.to_owned(),
        })
    }

    fn request(&self, method: reqwest::Method, path: &str) -> reqwest::RequestBuilder {
        self.client
            .request(method, format!("{}{path}", self.base))
            .bearer_auth(&self.token)
            .header("X-Requested-With", "aphel")
    }

    pub async fn config(&self) -> Result<AgentConfig> {
        let response = self
            .request(reqwest::Method::GET, "/config")
            .timeout(Duration::from_secs(30))
            .send()
            .await
            .context("cannot reach Aphel")?;
        data(response).await
    }

    pub async fn heartbeat(&self, host: &str, sources: &[String]) -> Result<()> {
        let response = self
            .request(reqwest::Method::POST, "/heartbeat")
            .timeout(Duration::from_secs(30))
            .json(&Heartbeat {
                version: env!("CARGO_PKG_VERSION"),
                host,
                sources,
            })
            .send()
            .await
            .context("cannot reach Aphel")?;
        ok(response).await
    }

    pub async fn upload(
        &self,
        folder_id: &str,
        relative_path: &str,
        name: &str,
        bytes: Vec<u8>,
    ) -> Result<Received, UploadError> {
        let form = Form::new()
            .text("folder_id", folder_id.to_owned())
            .text("relative_path", relative_path.to_owned())
            .part("file", Part::bytes(bytes).file_name(name.to_owned()));
        let response = self
            .request(reqwest::Method::POST, "/files")
            .timeout(Duration::from_secs(600))
            .multipart(form)
            .send()
            .await
            .map_err(|error| UploadError::Other(anyhow!("cannot reach Aphel: {error}")))?;
        let status = response.status();
        if status.is_success() {
            return data(response).await.map_err(UploadError::Other);
        }
        let failure = failure(response).await;
        match (status, failure.0.as_str()) {
            (StatusCode::PAYLOAD_TOO_LARGE, _) | (_, "file_too_large") => {
                Err(UploadError::TooLarge)
            }
            (_, "connector_folder_not_found") => Err(UploadError::UnknownFolder),
            _ => Err(UploadError::Other(anyhow!(
                "{} {}: {}",
                status.as_u16(),
                failure.0,
                failure.1
            ))),
        }
    }

    pub async fn report_filing(&self, file_id: &str, result: Result<&str, &str>) -> Result<()> {
        let (path, error) = match result {
            Ok(path) => (Some(path), None),
            Err(error) => (None, Some(error)),
        };
        let response = self
            .request(reqwest::Method::POST, &format!("/files/{file_id}/filing"))
            .timeout(Duration::from_secs(30))
            .json(&FilingReport { path, error })
            .send()
            .await
            .context("cannot reach Aphel")?;
        ok(response).await
    }

    pub async fn next_request(&self, wait_seconds: u32) -> Result<Option<QueryRequest>> {
        let response = self
            .request(reqwest::Method::GET, "/requests")
            .query(&[("wait", wait_seconds)])
            .timeout(Duration::from_secs(u64::from(wait_seconds) + 30))
            .send()
            .await
            .context("cannot reach Aphel")?;
        if response.status() == StatusCode::NO_CONTENT {
            return Ok(None);
        }
        data(response).await.map(Some)
    }

    pub async fn answer(
        &self,
        request_id: &str,
        result: Result<Vec<Map<String, Value>>, String>,
    ) -> Result<()> {
        let body = match result {
            Ok(rows) => QueryAnswer {
                rows: Some(rows),
                error: None,
            },
            Err(error) => QueryAnswer {
                rows: None,
                error: Some(error),
            },
        };
        let response = self
            .request(
                reqwest::Method::POST,
                &format!("/requests/{request_id}/result"),
            )
            .timeout(Duration::from_secs(120))
            .json(&body)
            .send()
            .await
            .context("cannot reach Aphel")?;
        ok(response).await
    }
}

async fn failure(response: Response) -> (String, String) {
    let status = response.status();
    match response.json::<ErrorEnvelope>().await {
        Ok(envelope) => (envelope.error.code, envelope.error.message),
        Err(_) => (
            status.as_u16().to_string(),
            status.canonical_reason().unwrap_or("").to_owned(),
        ),
    }
}

async fn ok(response: Response) -> Result<()> {
    if response.status().is_success() {
        return Ok(());
    }
    let status = response.status();
    let (code, message) = failure(response).await;
    Err(anyhow!(
        "Aphel answered {} {code}: {message}",
        status.as_u16()
    ))
}

async fn data<T: serde::de::DeserializeOwned>(response: Response) -> Result<T> {
    if !response.status().is_success() {
        let status = response.status();
        let (code, message) = failure(response).await;
        return Err(anyhow!(
            "Aphel answered {} {code}: {message}",
            status.as_u16()
        ));
    }
    let envelope: Envelope<T> = response
        .json()
        .await
        .context("unexpected answer from Aphel")?;
    Ok(envelope.data)
}
