use aphel_contract::{ContractDescriptor, KeyEntry, KeyKind, contract};

pub const KEY: &str = "dependencies";
pub const DEPENDENCY_ADDED: &str = "dependency.added";
pub const DEPENDENCY_REMOVED: &str = "dependency.removed";
pub const DEPENDENCY_RESOLVED: &str = "dependency.resolved";
pub const DEPENDENCIES_OPEN: &str = "dependencies_open";

pub const DESCRIPTOR: ContractDescriptor = ContractDescriptor {
    contract: contract!("dependencies", "1.0.0"),
    entries: &[
        KeyEntry::new(
            "dependencies.writer",
            KeyKind::ExtensionPoint,
            "Adds and lists \"record A depends on record B\" links between staged records of any type, inside the caller's transaction",
        ),
        KeyEntry::new(
            DEPENDENCY_ADDED,
            KeyKind::Event,
            "A record started depending on another record",
        ),
        KeyEntry::new(
            DEPENDENCY_REMOVED,
            KeyKind::Event,
            "A dependency between two records was removed",
        ),
        KeyEntry::new(
            DEPENDENCY_RESOLVED,
            KeyKind::Event,
            "A record this one depends on reached a done or canceled stage; payload carries how many dependencies are still open",
        ),
    ],
};
