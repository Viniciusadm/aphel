use aphel_kernel::modules::AppBuilder;

pub(crate) fn register(app: &mut AppBuilder) {
    app.on(aphel_kernel::records::RecordPurged, 10, |ctx, args| {
        Box::pin(async move { super::forget_record_links(ctx.tx, &args.record).await })
    });
}
