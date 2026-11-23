use aphel_sdk::workflow::{DefaultStage, StageKind};

pub(crate) fn generic_stages() -> Vec<DefaultStage> {
    vec![
        DefaultStage::new(StageKind::Open, 0, &[("pt-BR", "Nova"), ("en", "New")]),
        DefaultStage::new(
            StageKind::Open,
            0,
            &[("pt-BR", "Em andamento"), ("en", "In progress")],
        ),
        DefaultStage::new(
            StageKind::Done,
            0,
            &[("pt-BR", "Concluída"), ("en", "Done")],
        ),
        DefaultStage::new(
            StageKind::Canceled,
            0,
            &[("pt-BR", "Cancelada"), ("en", "Canceled")],
        ),
    ]
}
