use std::io::{BufRead, Write};
use std::path::Path;

use anyhow::{Context, Result, bail};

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

fn quoted(value: &str) -> String {
    format!("\"{}\"", value.replace('\\', "\\\\").replace('"', "\\\""))
}

pub fn write(path: &Path) -> Result<()> {
    println!(
        "No configuration found at {}. Answer two questions to create it.\n",
        path.display()
    );
    let mut url = String::new();
    while url.is_empty() {
        let typed = ask("Aphel address (for example https://aphel.example.com): ")?;
        let typed = typed.trim_end_matches('/');
        if typed.is_empty() {
            continue;
        }
        url = if typed.starts_with("http://") || typed.starts_with("https://") {
            typed.to_owned()
        } else {
            format!("https://{typed}")
        };
    }
    let mut token = String::new();
    while token.is_empty() {
        let typed = ask("Connector token (Integrações › Conectores locais, starts with apc_): ")?;
        if typed.starts_with("apc_") {
            token = typed;
        } else if !typed.is_empty() {
            println!("  The token starts with apc_. Create a new one in Aphel if you lost it.");
        }
    }
    let text = format!(
        "url = {}\ntoken = {}\n\n[upload]\nfiles_per_minute = 120\nscan_minutes = 10\n",
        quoted(&url),
        quoted(&token)
    );
    std::fs::write(path, text)
        .with_context(|| format!("cannot write the configuration file {}", path.display()))?;
    println!(
        "\nSaved {}. Add the [sources] of local systems there when Aphel asks for them.\n",
        path.display()
    );
    Ok(())
}
