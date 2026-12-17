use async_trait::async_trait;
use clap::{ArgMatches, Args, Command, FromArgMatches, Subcommand};

use crate::jobs::reread_job;
use crate::store;
use aphel_kernel::config::AppConfig;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{CommandResult, ModuleCommand, connect_with_modules};
use aphel_sdk::platform::application::shared::JobQueue;
use aphel_sdk::platform::infrastructure::jobs::MySqlJobQueue;

#[derive(Debug, Subcommand)]
enum MessagingCommand {
    #[command(
        about = "Read the latest emails of each mailbox again and fix the text and formatting of the ones already stored; nothing new is created"
    )]
    Reread(RereadArgs),
}

#[derive(Debug, Args)]
struct RereadArgs {
    #[arg(
        long,
        default_value_t = 300,
        help = "How many of the latest emails of each mailbox"
    )]
    last: u64,
}

pub(crate) struct MessagingCli;

#[async_trait]
impl ModuleCommand for MessagingCli {
    fn command(&self) -> Command {
        MessagingCommand::augment_subcommands(Command::new("messaging").subcommand_required(true))
    }

    async fn run(&self, config: AppConfig, matches: &ArgMatches) -> CommandResult {
        let MessagingCommand::Reread(args) = MessagingCommand::from_arg_matches(matches)?;
        let database_url = config
            .database_url
            .as_deref()
            .ok_or_else(|| AppError::Configuration("DATABASE_URL is not configured".to_owned()))?;
        let pool = connect_with_modules(database_url).await?;
        let queue = MySqlJobQueue::new(pool.clone());
        for channel in store::polling_channels(&pool).await? {
            let Some(until) = channel.imap_last_uid else {
                continue;
            };
            queue
                .enqueue_now(reread_job(
                    channel.id,
                    until.saturating_sub(args.last),
                    until,
                ))
                .await?;
            tracing::info!(channel = %channel.name, "mailbox queued to be read again by the worker");
        }
        pool.close().await;
        Ok(())
    }
}
