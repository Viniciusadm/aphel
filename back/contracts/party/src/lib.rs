use aphel_contract::{
    Contract, ContractDescriptor, ExtensionPoint, KeyEntry, KeyKind, contract, extension_point,
};
use serde::{Deserialize, Serialize};

pub const CONTRACT: Contract = contract!("party", "1.0.0");
pub const CONTACT_POINTS: ExtensionPoint<ContactPoints> = extension_point!("party.contact_points");
pub const DESCRIPTOR: ContractDescriptor = ContractDescriptor {
    contract: CONTRACT,
    entries: &[
        KeyEntry::new(
            "party.associations",
            KeyKind::ExtensionPoint,
            "Owner-provided associated record identities for parties",
        ),
        KeyEntry::new(
            "party.contact_points",
            KeyKind::ExtensionPoint,
            "Entity field mappings for party email, phone and web contact points and for identifiers such as CPF or CNPJ",
        ),
        KeyEntry::new(
            "party.capture_defaults",
            KeyKind::ExtensionPoint,
            "Optional owner-provided initial fields for captured parties",
        ),
    ],
};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ContactPointKind {
    Email,
    Phone,
    Web,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ContactPoint {
    pub field: String,
    pub kind: ContactPointKind,
}
impl ContactPoint {
    pub fn new(field: impl Into<String>, kind: ContactPointKind) -> Self {
        Self {
            field: field.into(),
            kind,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PartyIdentifier {
    pub field: String,
    pub scheme: String,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct ContactPoints {
    points: Vec<ContactPoint>,
    identifiers: Vec<PartyIdentifier>,
}
impl ContactPoints {
    pub fn new(points: impl IntoIterator<Item = ContactPoint>) -> Self {
        Self {
            points: points.into_iter().collect(),
            identifiers: Vec::new(),
        }
    }
    pub fn identified_by(mut self, field: impl Into<String>, scheme: impl Into<String>) -> Self {
        self.identifiers.push(PartyIdentifier {
            field: field.into(),
            scheme: scheme.into(),
        });
        self
    }
    pub fn identifiers(&self) -> &[PartyIdentifier] {
        &self.identifiers
    }
    pub fn identifier_fields(&self, scheme: &str) -> impl Iterator<Item = &str> {
        self.identifiers
            .iter()
            .filter(move |identifier| identifier.scheme == scheme)
            .map(|identifier| identifier.field.as_str())
    }
    pub fn columns(&self) -> Vec<String> {
        let mut columns = Vec::new();
        for field in self
            .points
            .iter()
            .map(|point| &point.field)
            .chain(self.identifiers.iter().map(|identifier| &identifier.field))
        {
            if !columns.contains(field) {
                columns.push(field.clone());
            }
        }
        columns
    }
    pub fn fields(&self, kind: ContactPointKind) -> impl Iterator<Item = &str> {
        self.points
            .iter()
            .filter(move |point| point.kind == kind)
            .map(|point| point.field.as_str())
    }
}
