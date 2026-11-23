pub(crate) fn format(cnpj: &str) -> String {
    if cnpj.len() != 14 {
        return cnpj.to_owned();
    }
    format!(
        "{}.{}.{}/{}-{}",
        &cnpj[0..2],
        &cnpj[2..5],
        &cnpj[5..8],
        &cnpj[8..12],
        &cnpj[12..14]
    )
}
