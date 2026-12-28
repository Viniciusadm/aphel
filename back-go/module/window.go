package module

const (
	usualWindow = 25
	widestPage  = 100
)

type Window struct {
	Page    *uint64 `json:"page"`
	PerPage *uint64 `json:"per_page"`
}

func (w Window) Bounds() (offset, limit int) {
	page, size := uint64(1), uint64(usualWindow)
	if w.PerPage != nil {
		size = min(max(*w.PerPage, 1), widestPage)
	}
	if w.Page != nil {
		page = max(*w.Page, 1)
	}
	return int((page - 1) * size), int(size)
}
