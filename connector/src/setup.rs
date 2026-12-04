use std::io::{BufRead, Write};
use std::path::Path;

use anyhow::{Context, Result, anyhow, bail};

fn ask(question: &str) -> Result<String> {
    print!("{question}");
    std::io::stdout().flush()?;
    let mut answer = String::new();
    if std::io::stdin().lock().read_line(&mut answer)? == 0 {
        bail!("no answer was typed");
    }
    Ok(answer.trim().to_owned())
}

pub fn confirm(question: &str) -> Result<bool> {
    Ok(matches!(
        ask(question)?.to_lowercase().as_str(),
        "y" | "yes" | "s" | "sim"
    ))
}

pub fn pause() {
    print!("\nPress Enter to close this window...");
    let _ = std::io::stdout().flush();
    let mut line = String::new();
    let _ = std::io::stdin().lock().read_line(&mut line);
}

pub fn normalize_url(typed: &str) -> Option<String> {
    let typed = typed.trim().trim_end_matches('/');
    if typed.is_empty() || typed.contains(char::is_whitespace) {
        return None;
    }
    Some(
        if typed.starts_with("http://") || typed.starts_with("https://") {
            typed.to_owned()
        } else {
            format!("https://{typed}")
        },
    )
}

pub fn valid_token(token: &str) -> bool {
    token.starts_with("apc_") && token.len() > 8 && !token.contains(char::is_whitespace)
}

pub fn save(path: &Path, url: &str, token: &str) -> Result<()> {
    let url = normalize_url(url)
        .ok_or_else(|| anyhow!("the address must look like https://aphel.example.com"))?;
    let token = token.trim();
    if !valid_token(token) {
        bail!("the token is the connector token shown in Aphel, starting with apc_");
    }
    let mut document: toml::Table = if path.exists() {
        std::fs::read_to_string(path)
            .with_context(|| format!("cannot read {}", path.display()))?
            .parse()
            .with_context(|| format!("invalid configuration in {}", path.display()))?
    } else {
        let mut upload = toml::Table::new();
        upload.insert("files_per_minute".to_owned(), toml::Value::Integer(120));
        upload.insert("scan_minutes".to_owned(), toml::Value::Integer(10));
        let mut document = toml::Table::new();
        document.insert("upload".to_owned(), toml::Value::Table(upload));
        document
    };
    document.insert("url".to_owned(), toml::Value::String(url));
    document.insert("token".to_owned(), toml::Value::String(token.to_owned()));
    let mut ordered = toml::Table::new();
    for key in ["url", "token"] {
        if let Some(value) = document.remove(key) {
            ordered.insert(key.to_owned(), value);
        }
    }
    ordered.extend(document);
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent)
            .with_context(|| format!("cannot create the folder {}", parent.display()))?;
    }
    std::fs::write(path, toml::to_string(&ordered)?)
        .with_context(|| format!("cannot write the configuration file {}", path.display()))?;
    Ok(())
}

pub fn write(path: &Path) -> Result<()> {
    println!(
        "Configuration: {}\nAnswer two questions; anything else in the file is kept.\n",
        path.display()
    );
    let url = loop {
        if let Some(url) = normalize_url(&ask(
            "Aphel address (for example https://aphel.example.com): ",
        )?) {
            break url;
        }
    };
    let token = loop {
        let typed = ask("Connector token (Integrações › Conectores locais, starts with apc_): ")?;
        if valid_token(&typed) {
            break typed;
        }
        if !typed.is_empty() {
            println!("  The token starts with apc_. Create a new one in Aphel if you lost it.");
        }
    };
    save(path, &url, &token)?;
    println!("\nSaved {}.\n", path.display());
    Ok(())
}
