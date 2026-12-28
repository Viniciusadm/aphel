use aphel_plugin_sdk::{Ctx, Plugin, PluginError, Request, Response, Result, Value, export_plugin, json};

struct Probe;

impl Plugin for Probe {
    fn on_route(&self, ctx: &Ctx, request: &Request) -> Result<Response> {
        match (request.method.as_str(), request.route.as_str()) {
            ("POST", "/call") => {
                let body: Value = request.body()?;
                let operation = body["operation"].as_str().unwrap_or_default().to_owned();
                let answer: Value = ctx.invoke(&operation, body["input"].clone())?;
                Ok(Response::ok(answer))
            }
            ("POST", "/answer") => {
                let body: Value = request.body()?;
                let op = body["op"].as_str().unwrap_or_default().to_owned();
                ctx.kv("answers").set(&op, &body["answer"])?;
                Ok(Response::ok(json!({ "ok": true })))
            }
            ("GET", "/received") => {
                let received: Vec<(String, Value)> = ctx.kv("received").list()?;
                Ok(Response::ok(received))
            }
            _ => Err(PluginError::not_found("route_not_found", "no route")),
        }
    }

    fn on_contribution(&self, ctx: &Ctx, _point: &str, name: &str, input: Value) -> Result<Value> {
        let op = input["op"].as_str().unwrap_or_default().to_owned();
        ctx.kv("received").set(&format!("{name}.{op}"), &input)?;
        let answer: Option<Value> = ctx.kv("answers").get(&op)?;
        match answer {
            Some(Value::String(problem)) => Err(PluginError::new("probe_failed", problem)),
            Some(answer) => Ok(answer),
            None => Ok(json!({})),
        }
    }
}

export_plugin!(Probe);
