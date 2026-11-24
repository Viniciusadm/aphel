use anyhow::{Result, anyhow, bail};
use base64::Engine;
use rsfbclient::charset::{self, Charset};
use rsfbclient::prelude::{TrDataAccessMode, TransactionConfiguration};
use rsfbclient::{Connection, Queryable, Row, RustFbClient, SqlType};
use serde_json::{Map, Number, Value};

use crate::config::FirebirdConfig;

pub const MAX_ROWS: usize = 10_000;

fn charset(name: &str) -> Result<Charset> {
    Ok(match name.to_uppercase().replace(['-', '_'], "").as_str() {
        "UTF8" => charset::UTF_8,
        "WIN1252" => charset::WIN_1252,
        "WIN1250" => charset::WIN_1250,
        "ISO88591" => charset::ISO_8859_1,
        "ASCII" => charset::ASCII,
        other => bail!(
            "unsupported Firebird charset {other}; use UTF8, WIN1252, WIN1250, ISO8859_1 or ASCII"
        ),
    })
}

fn connect(config: &FirebirdConfig) -> Result<Connection<RustFbClient>> {
    let read_only = TransactionConfiguration {
        data_access: TrDataAccessMode::ReadOnly,
        ..Default::default()
    };
    rsfbclient::builder_pure_rust()
        .host(config.host.as_str())
        .port(config.port)
        .db_name(config.database.as_str())
        .user(config.user.as_str())
        .pass(config.password.as_str())
        .charset(charset(&config.charset)?)
        .transaction(read_only)
        .connect()
        .map_err(|error| {
            anyhow!(
                "cannot connect to Firebird at {}:{}: {error}",
                config.host,
                config.port
            )
        })
}

pub fn check(config: &FirebirdConfig) -> Result<String> {
    let mut connection = connect(config)?;
    let rows: Vec<Row> = connection
        .query(
            "SELECT rdb$get_context('SYSTEM', 'ENGINE_VERSION') FROM rdb$database",
            (),
        )
        .map_err(|error| anyhow!("{error}"))?;
    let version = rows
        .first()
        .and_then(|row| row.cols.first())
        .map(|column| sql_to_json(&column.value))
        .and_then(|value| value.as_str().map(str::to_owned))
        .unwrap_or_default();
    Ok(version)
}

pub fn run(
    config: &FirebirdConfig,
    statement: &str,
    params: &Value,
) -> Result<Vec<Map<String, Value>>> {
    ensure_read_only(statement)?;
    let (sql, names) = positional(statement);
    let values = names
        .iter()
        .map(|name| {
            let value = params.get(name).unwrap_or(&Value::Null);
            json_to_sql(value).map_err(|error| anyhow!("parameter {name}: {error}"))
        })
        .collect::<Result<Vec<_>>>()?;
    let mut connection = connect(config)?;
    let mut rows = Vec::new();
    for row in connection
        .query_iter::<Vec<SqlType>, Row>(&sql, values)
        .map_err(|error| anyhow!("{error}"))?
    {
        let row = row.map_err(|error| anyhow!("{error}"))?;
        if rows.len() == MAX_ROWS {
            bail!("the query returned more than {MAX_ROWS} rows; add a filter to it");
        }
        rows.push(
            row.cols
                .iter()
                .map(|column| (column.name.trim().to_owned(), sql_to_json(&column.value)))
                .collect(),
        );
    }
    Ok(rows)
}

fn ensure_read_only(statement: &str) -> Result<()> {
    let first = strip_leading_comments(statement)
        .split(|character: char| !character.is_ascii_alphabetic())
        .next()
        .unwrap_or("")
        .to_ascii_uppercase();
    if first != "SELECT" && first != "WITH" {
        bail!("only SELECT queries are run on local sources");
    }
    Ok(())
}

fn strip_leading_comments(mut text: &str) -> &str {
    loop {
        text = text.trim_start();
        if let Some(rest) = text.strip_prefix("--") {
            text = rest.split_once('\n').map(|(_, after)| after).unwrap_or("");
        } else if let Some(rest) = text.strip_prefix("/*") {
            text = rest.split_once("*/").map(|(_, after)| after).unwrap_or("");
        } else {
            return text;
        }
    }
}

pub fn positional(statement: &str) -> (String, Vec<String>) {
    let characters: Vec<char> = statement.chars().collect();
    let mut sql = String::with_capacity(statement.len());
    let mut names = Vec::new();
    let mut position = 0;
    while position < characters.len() {
        let current = characters[position];
        let next = characters.get(position + 1).copied();
        match current {
            '\'' | '"' => {
                let quote = current;
                sql.push(quote);
                position += 1;
                while position < characters.len() {
                    sql.push(characters[position]);
                    if characters[position] == quote {
                        if characters.get(position + 1) == Some(&quote) {
                            sql.push(quote);
                            position += 2;
                            continue;
                        }
                        break;
                    }
                    position += 1;
                }
                position += 1;
            }
            '-' if next == Some('-') => {
                while position < characters.len() && characters[position] != '\n' {
                    sql.push(characters[position]);
                    position += 1;
                }
            }
            '/' if next == Some('*') => {
                let end = (position + 2..characters.len().saturating_sub(1))
                    .find(|&index| characters[index] == '*' && characters[index + 1] == '/')
                    .map(|index| index + 2)
                    .unwrap_or(characters.len());
                sql.extend(&characters[position..end]);
                position = end;
            }
            ':' if next
                .is_some_and(|character| character.is_ascii_alphabetic() || character == '_') =>
            {
                let start = position + 1;
                let mut end = start;
                while end < characters.len()
                    && (characters[end].is_ascii_alphanumeric() || characters[end] == '_')
                {
                    end += 1;
                }
                names.push(characters[start..end].iter().collect());
                sql.push('?');
                position = end;
            }
            _ => {
                sql.push(current);
                position += 1;
            }
        }
    }
    (sql, names)
}

fn json_to_sql(value: &Value) -> Result<SqlType> {
    Ok(match value {
        Value::Null => SqlType::Null,
        Value::Bool(flag) => SqlType::Integer(i64::from(*flag)),
        Value::Number(number) => match number.as_i64() {
            Some(integer) => SqlType::Integer(integer),
            None => SqlType::Floating(
                number
                    .as_f64()
                    .ok_or_else(|| anyhow!("number out of range"))?,
            ),
        },
        Value::String(text) => SqlType::Text(text.clone()),
        Value::Array(_) | Value::Object(_) => {
            bail!("lists and objects are not accepted as query parameters")
        }
    })
}

fn sql_to_json(value: &SqlType) -> Value {
    match value {
        SqlType::Text(text) => Value::String(text.trim_end().to_owned()),
        SqlType::Integer(integer) => Value::Number((*integer).into()),
        SqlType::Int128(integer) => Value::String(integer.to_string()),
        SqlType::Floating(float) => Number::from_f64(*float)
            .map(Value::Number)
            .unwrap_or(Value::Null),
        SqlType::Timestamp(timestamp) => {
            Value::String(timestamp.format("%Y-%m-%dT%H:%M:%S").to_string())
        }
        SqlType::Binary(bytes) => match std::str::from_utf8(bytes) {
            Ok(text) => Value::String(text.to_owned()),
            Err(_) => Value::String(base64::engine::general_purpose::STANDARD.encode(bytes)),
        },
        SqlType::Boolean(flag) => Value::Bool(*flag),
        SqlType::Null => Value::Null,
    }
}
