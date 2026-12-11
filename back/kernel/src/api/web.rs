use axum::Router;
use axum::extract::Request;
use axum::http::{HeaderValue, StatusCode, Uri, header};
use axum::response::{IntoResponse, Redirect, Response};
use rust_embed::Embed;
use serde_json::Value;
use tower::ServiceExt;

use crate::api::dto::organization::BrandResponse;
use crate::api::error::app_error;
use crate::api::state::AppState;
use crate::application::organization_profile::{RECOVERY_APP_PATH, RESERVED_PREFIX};
use crate::domain::organization_profile::{Branding, DEFAULT_THEME_COLOR};
use crate::errors::AppError;
use crate::modules::{
    SITE_RESERVED_SEGMENT, SiteMountPrefix, SiteRequestHandler, SiteSurface, public_app_paths,
    public_tools_url,
};

#[derive(Embed)]
#[folder = "../../web/dist"]
#[allow_missing = true]
struct WebAssets;

const CORE_ISLANDS_DIR: &str = "islands";

fn island_segment(value: &str) -> bool {
    !value.is_empty()
        && value.len() <= 40
        && value
            .chars()
            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '_' || c == '-')
}

pub fn core_island(owner: &str, name: &str) -> Option<Vec<u8>> {
    if !island_segment(owner) || !island_segment(name) {
        return None;
    }
    let path = format!("{CORE_ISLANDS_DIR}/{owner}/{name}.js");
    WebAssets::get(&path)?;
    Some(format!("export {{ default }} from \"{RESERVED_PREFIX}/{path}\";\n").into_bytes())
}

const INDEX_FILE: &str = "index.html";
const HASHED_ASSETS_PREFIX: &str = "assets/";
const DOCS_PREFIX: &str = "docs";
const DOCS_HASHED_ASSETS_PREFIX: &str = "docs/_astro/";
const DOCS_NOT_FOUND_FILE: &str = "docs/404.html";
const LLMS_INDEX_PATH: &str = "llms.txt";
const LLMS_FULL_PATH: &str = "llms-full.txt";
const SERVICE_WORKER_FILE: &str = "sw.js";
const MANIFEST_FILE: &str = "manifest.webmanifest";
const BASE_META_PLACEHOLDER: &str = "<head>";

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AppMountPrefix(pub String);

#[derive(Debug, Clone)]
pub struct PublicToolsBase(pub String);

#[derive(Debug, Clone)]
struct Embeddable;

#[derive(Debug, Clone)]
pub struct ShellBranding(pub Branding);

#[derive(Debug, PartialEq, Eq)]
enum Target {
    Reserved(String),
    App(String),
    Site(String),
    Redirect(String),
    NotFound,
}

struct SiteClaim<'a> {
    prefix: &'a str,
    host: Option<&'a str>,
}

fn host_matches(request_host: Option<&str>, configured: &str) -> bool {
    request_host.is_some_and(|host| {
        let host = host.to_ascii_lowercase();
        host == configured || host.split(':').next() == Some(configured)
    })
}

fn canonical_site_location(
    config: &crate::application::organization_profile::OrganizationConfig,
    request_host: Option<&str>,
    uri: &Uri,
) -> Option<String> {
    let site = &config.mounts.site;
    site.host.as_ref()?;
    if !site
        .redirect_hosts
        .iter()
        .any(|host| host_matches(request_host, host))
    {
        return None;
    }
    let base = config.site_base_url();
    let origin = match base.find("://") {
        Some(start) => base[start + 3..]
            .find('/')
            .map_or(base.as_str(), |end| &base[..start + 3 + end]),
        None => base.as_str(),
    };
    Some(format!(
        "{origin}{}",
        uri.path_and_query()
            .map_or("/", axum::http::uri::PathAndQuery::as_str)
    ))
}

fn mounted_under<'a>(path: &'a str, prefix: &str) -> Option<&'a str> {
    let rest = path.strip_prefix(prefix)?;
    (rest.is_empty() || rest.starts_with('/')).then_some(rest)
}

fn resolve(
    path: &str,
    request_host: Option<&str>,
    app_prefix: &str,
    site: Option<SiteClaim<'_>>,
) -> Target {
    if mounted_under(path, RECOVERY_APP_PATH).is_some() {
        return Target::App(RECOVERY_APP_PATH.to_owned());
    }
    if let Some(rest) = mounted_under(path, RESERVED_PREFIX) {
        return Target::Reserved(rest.trim_start_matches('/').to_owned());
    }
    let app = (app_prefix.is_empty() || mounted_under(path, app_prefix).is_some())
        .then_some(app_prefix.len());
    let site = site
        .filter(|site| {
            site.host
                .is_none_or(|host| host_matches(request_host, host))
        })
        .filter(|site| site.prefix.is_empty() || mounted_under(path, site.prefix).is_some());
    match (app, site) {
        (Some(app_length), Some(site))
            if site.prefix.len() > app_length
                || (site.prefix.len() == app_length && site.host.is_some()) =>
        {
            Target::Site(site.prefix.to_owned())
        }
        (Some(_), _) => Target::App(app_prefix.to_owned()),
        (None, Some(site)) => Target::Site(site.prefix.to_owned()),
        (None, None) if path == "/" => Target::Redirect(format!("{app_prefix}/")),
        (None, None) => Target::NotFound,
    }
}

pub async fn dispatch(state: AppState, mounted: Router, request: Request) -> Response {
    let path = request.uri().path().to_owned();
    if path == "/api" || path.starts_with("/api/") {
        return app_error(AppError::NotFound("route was not found".to_owned()));
    }
    let config = state.organization_config.snapshot();
    let handler = state
        .app
        .contributions::<dyn SiteRequestHandler>()
        .into_iter()
        .next();
    let request_host = request
        .headers()
        .get(header::HOST)
        .and_then(|value| value.to_str().ok())
        .map(str::to_owned);
    if handler.is_some()
        && let Some(location) =
            canonical_site_location(&config, request_host.as_deref(), request.uri())
    {
        return match HeaderValue::from_str(&location) {
            Ok(location) => (
                StatusCode::MOVED_PERMANENTLY,
                [(header::LOCATION, location)],
            )
                .into_response(),
            Err(_) => StatusCode::BAD_REQUEST.into_response(),
        };
    }
    let site = handler.as_ref().map(|_| SiteClaim {
        prefix: config.mounts.site.prefix(),
        host: config.mounts.site.host.as_deref(),
    });
    match resolve(&path, request_host.as_deref(), config.app_prefix(), site) {
        Target::Reserved(rest) => match (
            handler,
            mounted_under(&format!("/{rest}"), &format!("/{SITE_RESERVED_SEGMENT}")),
        ) {
            (Some(handler), Some(_)) => {
                let prefix = format!("{RESERVED_PREFIX}/{SITE_RESERVED_SEGMENT}");
                let mut request = request;
                if let Err(status) = strip_mount(&prefix, &mut request) {
                    return status.into_response();
                }
                handler.serve_reserved(&state, request).await
            }
            _ => serve_reserved(&rest, config.app_prefix(), Some(&config.branding)),
        },
        Target::App(prefix) => {
            let mut request = request;
            if serves_public_tool(&state, &path, &prefix) {
                request.extensions_mut().insert(Embeddable);
            }
            request
                .extensions_mut()
                .insert(PublicToolsBase(public_tools_url(&state)));
            request
                .extensions_mut()
                .insert(ShellBranding(config.branding.clone()));
            serve_app(mounted, prefix, request).await
        }
        Target::Site(prefix) => match handler {
            Some(_) if serves_public_tool(&state, &path, &prefix) => {
                let mut request = request;
                request.extensions_mut().insert(SiteSurface);
                request
                    .extensions_mut()
                    .insert(PublicToolsBase(public_tools_url(&state)));
                request
                    .extensions_mut()
                    .insert(ShellBranding(config.branding.clone()));
                serve_app(mounted, prefix, request).await
            }
            Some(handler) => serve_site(&state, handler.as_ref(), prefix, request).await,
            None => StatusCode::NOT_FOUND.into_response(),
        },
        Target::Redirect(location) => Redirect::temporary(&location).into_response(),
        Target::NotFound => StatusCode::NOT_FOUND.into_response(),
    }
}

fn serves_public_tool(state: &AppState, path: &str, prefix: &str) -> bool {
    let first = path
        .strip_prefix(prefix)
        .unwrap_or(path)
        .trim_start_matches('/')
        .split('/')
        .next()
        .unwrap_or_default();
    !first.is_empty() && public_app_paths(state).contains(&first)
}

fn strip_mount(prefix: &str, request: &mut Request) -> Result<(), StatusCode> {
    let uri = request.uri();
    let rest = uri
        .path()
        .strip_prefix(prefix)
        .filter(|rest| !rest.is_empty())
        .unwrap_or("/");
    let rewritten = match uri.query() {
        Some(query) => format!("{rest}?{query}"),
        None => rest.to_owned(),
    };
    let rewritten = rewritten
        .parse::<Uri>()
        .map_err(|_| StatusCode::BAD_REQUEST)?;
    *request.uri_mut() = rewritten;
    Ok(())
}

async fn serve_site(
    state: &AppState,
    handler: &dyn SiteRequestHandler,
    prefix: String,
    mut request: Request,
) -> Response {
    if let Err(status) = strip_mount(&prefix, &mut request) {
        return status.into_response();
    }
    request.extensions_mut().insert(SiteMountPrefix(prefix));
    handler.serve(state, request).await
}

async fn serve_app(mounted: Router, prefix: String, mut request: Request) -> Response {
    if let Err(status) = strip_mount(&prefix, &mut request) {
        return status.into_response();
    }
    request.extensions_mut().insert(AppMountPrefix(prefix));
    match mounted.oneshot(request).await {
        Ok(response) => response,
        Err(never) => match never {},
    }
}

fn html_attribute(value: &str) -> String {
    value
        .replace('&', "&amp;")
        .replace('"', "&quot;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
}

pub async fn serve_app_shell(request: Request) -> Response {
    let prefix = request
        .extensions()
        .get::<AppMountPrefix>()
        .map(|prefix| prefix.0.clone())
        .unwrap_or_default();
    if looks_like_file(request.uri().path()) {
        return StatusCode::NOT_FOUND.into_response();
    }
    let Some(index) = WebAssets::get(INDEX_FILE) else {
        return (
            StatusCode::SERVICE_UNAVAILABLE,
            "frontend build not found; run `npm run build` in web/",
        )
            .into_response();
    };
    let public_base = request
        .extensions()
        .get::<PublicToolsBase>()
        .map(|base| html_attribute(&base.0))
        .unwrap_or_default();
    let surface = match request.extensions().get::<SiteSurface>() {
        Some(_) => "<meta name=\"aphel-surface\" content=\"site\" />",
        None => "",
    };
    let html = String::from_utf8_lossy(&index.data).replacen(
        BASE_META_PLACEHOLDER,
        &format!(
            "{BASE_META_PLACEHOLDER}<meta name=\"aphel-base\" content=\"{prefix}\" /><meta name=\"aphel-public-base\" content=\"{public_base}\" />{surface}"
        ),
        1,
    );
    let html = match request.extensions().get::<ShellBranding>() {
        Some(ShellBranding(branding)) => brand_shell(html, branding),
        None => html,
    };
    let embeddable = request.extensions().get::<Embeddable>().is_some()
        || request.extensions().get::<SiteSurface>().is_some();
    let mut response = (
        [
            (header::CONTENT_TYPE, "text/html; charset=utf-8"),
            (header::CACHE_CONTROL, "no-cache"),
        ],
        html,
    )
        .into_response();
    if !embeddable {
        deny_foreign_frames(&mut response);
    }
    response
}

const DEFAULT_TITLE: &str = "<title>Aphel</title>";
const DEFAULT_APP_NAME: &str = "content=\"Aphel\"";
const DEFAULT_FAVICON: &str = "type=\"image/svg+xml\" href=\"/_aphel/favicon.svg\"";
const DEFAULT_ICON_192: &str = "href=\"/_aphel/icon-192.png\"";
const DEFAULT_APPLE_ICON: &str = "href=\"/_aphel/apple-touch-icon.png\"";

pub fn brand_shell(html: String, branding: &Branding) -> String {
    let brand = serde_json::to_string(&BrandResponse::from(branding)).unwrap_or_default();
    let icons = match (
        branding.icon_path(32),
        branding.icon_path(192),
        branding.icon_path(180),
    ) {
        (Some(small), Some(medium), Some(apple)) => Some([small, medium, apple]),
        _ => None,
    };
    apply_brand(
        html,
        branding.product_name(),
        branding.theme_color(),
        &brand,
        icons,
    )
}

fn apply_brand(
    html: String,
    name: &str,
    theme_color: &str,
    meta: &str,
    icons: Option<[String; 3]>,
) -> String {
    let name = html_attribute(name);
    let mut html = html
        .replacen(
            BASE_META_PLACEHOLDER,
            &format!(
                "{BASE_META_PLACEHOLDER}<meta name=\"aphel-brand\" content=\"{}\" />",
                html_attribute(meta)
            ),
            1,
        )
        .replace(DEFAULT_TITLE, &format!("<title>{name}</title>"))
        .replace(DEFAULT_APP_NAME, &format!("content=\"{name}\""))
        .replace(
            &format!("content=\"{DEFAULT_THEME_COLOR}\""),
            &format!("content=\"{}\"", html_attribute(theme_color)),
        );
    if let Some([small, medium, apple]) = icons {
        html = html
            .replace(
                DEFAULT_FAVICON,
                &format!("type=\"image/png\" href=\"{}\"", html_attribute(&small)),
            )
            .replace(
                DEFAULT_ICON_192,
                &format!("href=\"{}\"", html_attribute(&medium)),
            )
            .replace(
                DEFAULT_APPLE_ICON,
                &format!("href=\"{}\"", html_attribute(&apple)),
            );
    }
    html
}

pub(crate) struct ConsoleShellBrand {
    pub name: String,
    pub theme_color: String,
    pub meta: String,
    pub icon: Option<String>,
}

fn deny_foreign_frames(response: &mut Response) {
    response.headers_mut().insert(
        header::X_FRAME_OPTIONS,
        HeaderValue::from_static("SAMEORIGIN"),
    );
    response.headers_mut().insert(
        header::CONTENT_SECURITY_POLICY,
        HeaderValue::from_static("frame-ancestors 'self'"),
    );
}

pub(crate) fn serve_console_shell(path: &str, brand: Option<ConsoleShellBrand>) -> Response {
    if looks_like_file(path) {
        return StatusCode::NOT_FOUND.into_response();
    }
    let Some(index) = WebAssets::get(INDEX_FILE) else {
        return (
            StatusCode::SERVICE_UNAVAILABLE,
            "frontend build not found; run `npm run build` in web/",
        )
            .into_response();
    };
    let html = String::from_utf8_lossy(&index.data).replacen(
        BASE_META_PLACEHOLDER,
        &format!(
            "{BASE_META_PLACEHOLDER}<meta name=\"aphel-base\" content=\"\" /><meta name=\"aphel-surface\" content=\"console\" />"
        ),
        1,
    );
    let html = match brand {
        Some(brand) => {
            let icons = brand.icon.map(|icon| [icon.clone(), icon.clone(), icon]);
            apply_brand(html, &brand.name, &brand.theme_color, &brand.meta, icons)
        }
        None => html,
    };
    let mut response = (
        [
            (header::CONTENT_TYPE, "text/html; charset=utf-8"),
            (header::CACHE_CONTROL, "no-cache"),
        ],
        html,
    )
        .into_response();
    deny_foreign_frames(&mut response);
    response
}

pub(crate) fn serve_console_asset(path: &str) -> Response {
    match path {
        MANIFEST_FILE | SERVICE_WORKER_FILE => StatusCode::NOT_FOUND.into_response(),
        other => serve_reserved(other, "", None),
    }
}

fn serve_reserved(path: &str, app_prefix: &str, branding: Option<&Branding>) -> Response {
    let docs_hidden = branding.is_some_and(|branding| !branding.show_docs());
    if docs_hidden && (is_docs_path(path) || path == LLMS_INDEX_PATH || path == LLMS_FULL_PATH) {
        return StatusCode::NOT_FOUND.into_response();
    }
    let requested = match path {
        "" => return StatusCode::NOT_FOUND.into_response(),
        LLMS_INDEX_PATH => "docs/llms.txt",
        LLMS_FULL_PATH => "docs/llms-full.txt",
        MANIFEST_FILE => return manifest(app_prefix, branding),
        other => other,
    };
    if let Some(response) = embedded_file(requested) {
        return response;
    }
    if is_docs_path(path) {
        return docs_page(path);
    }
    StatusCode::NOT_FOUND.into_response()
}

fn manifest(app_prefix: &str, branding: Option<&Branding>) -> Response {
    let Some(file) = WebAssets::get(MANIFEST_FILE) else {
        return StatusCode::NOT_FOUND.into_response();
    };
    let Ok(mut manifest) = serde_json::from_slice::<Value>(&file.data) else {
        return StatusCode::INTERNAL_SERVER_ERROR.into_response();
    };
    let scope = format!("{app_prefix}/");
    if let Some(fields) = manifest.as_object_mut() {
        for field in ["id", "start_url", "scope"] {
            fields.insert(field.to_owned(), Value::String(scope.clone()));
        }
        if let Some(branding) = branding {
            brand_manifest(fields, branding);
        }
    }
    (
        [
            (header::CONTENT_TYPE, "application/manifest+json"),
            (header::CACHE_CONTROL, "no-cache"),
        ],
        manifest.to_string(),
    )
        .into_response()
}

fn brand_manifest(fields: &mut serde_json::Map<String, Value>, branding: &Branding) {
    let name = Value::String(branding.product_name().to_owned());
    fields.insert("name".to_owned(), name.clone());
    fields.insert("description".to_owned(), name);
    fields.insert(
        "short_name".to_owned(),
        Value::String(branding.short_name().to_owned()),
    );
    fields.insert(
        "theme_color".to_owned(),
        Value::String(branding.theme_color().to_owned()),
    );
    let icons: Vec<Value> = [192, 512]
        .into_iter()
        .filter_map(|size| {
            branding.icon_path(size).map(|src| {
                serde_json::json!({
                    "src": src,
                    "sizes": format!("{size}x{size}"),
                    "type": "image/png",
                    "purpose": "any",
                })
            })
        })
        .collect();
    if !icons.is_empty() {
        fields.insert("icons".to_owned(), Value::Array(icons));
    }
}

fn embedded_file(path: &str) -> Option<Response> {
    let file = WebAssets::get(path)?;
    let content_type = match path {
        SERVICE_WORKER_FILE => "text/javascript; charset=utf-8".to_owned(),
        _ => file.metadata.mimetype().to_owned(),
    };
    let cache_control =
        if path.starts_with(HASHED_ASSETS_PREFIX) || path.starts_with(DOCS_HASHED_ASSETS_PREFIX) {
            "public, max-age=31536000, immutable"
        } else {
            "no-cache"
        };

    let mut response = (
        [
            (header::CONTENT_TYPE, content_type),
            (header::CACHE_CONTROL, cache_control.to_owned()),
        ],
        file.data,
    )
        .into_response();
    if path == SERVICE_WORKER_FILE {
        response.headers_mut().insert(
            header::HeaderName::from_static("service-worker-allowed"),
            HeaderValue::from_static("/"),
        );
    }
    Some(response)
}

fn is_docs_path(path: &str) -> bool {
    path == DOCS_PREFIX || path.starts_with("docs/")
}

fn docs_page(path: &str) -> Response {
    let directory = path.trim_end_matches('/');
    if let Some(response) = embedded_file(&format!("{directory}/index.html")) {
        return response;
    }
    let mut response =
        embedded_file(DOCS_NOT_FOUND_FILE).unwrap_or_else(|| StatusCode::NOT_FOUND.into_response());
    *response.status_mut() = StatusCode::NOT_FOUND;
    response
}

const STATIC_EXTENSIONS: &[&str] = &[
    "js",
    "mjs",
    "css",
    "map",
    "png",
    "jpg",
    "jpeg",
    "gif",
    "svg",
    "webp",
    "avif",
    "ico",
    "woff",
    "woff2",
    "ttf",
    "otf",
    "json",
    "txt",
    "xml",
    "webmanifest",
    "wasm",
    "html",
    "pdf",
    "zip",
    "csv",
    "xlsx",
];

fn looks_like_file(path: &str) -> bool {
    path.rsplit('/')
        .next()
        .and_then(|segment| segment.rsplit_once('.'))
        .is_some_and(|(_, extension)| {
            STATIC_EXTENSIONS
                .iter()
                .any(|known| known.eq_ignore_ascii_case(extension))
        })
}
