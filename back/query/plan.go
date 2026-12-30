package query

import (
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/database"
	"aphel/field"
	"aphel/record"
)

const recordAlias = "r"

type Node interface {
	add(s *database.Statement, at *place)
}

type place struct {
	plan   *Plan
	entity *record.Entity
	alias  string
	depth  int
	joined bool
}

type Group struct {
	Or    bool
	Nodes []Node
}

type target struct {
	system    *record.Field
	custom    *field.Definition
	ownerTeam bool
	set       bool
}

type condition struct {
	target  target
	test    test
	negated bool
}

type related struct {
	relation *record.Relation
	target   *record.Entity
	visible  access.Visibility
	node     Node
	negated  bool
}

type Order struct {
	target     target
	kind       field.Type
	descending bool
	options    []string
}

type search struct {
	pattern string
	columns []*record.Field
	custom  []string
}

type Plan struct {
	Entity   *record.Entity
	Scope    *access.Scope
	Visible  access.Visibility
	Filter   []Node
	Sort     []Order
	Archived Archived
	Offset   int
	Limit    int

	search *search
	set    *ReferenceSet
}

func Matching(statement string, arguments ...any) Node { return written{statement, arguments} }

type written struct {
	statement string
	arguments []any
}

func (w written) add(s *database.Statement, at *place) {
	s.Add("("+strings.ReplaceAll(w.statement, "{record}", at.alias)+")", w.arguments...)
}

func (g Group) add(s *database.Statement, at *place) {
	joiner := " AND "
	if g.Or {
		joiner = " OR "
	}
	s.Add("(")
	if len(g.Nodes) == 0 {
		s.Add("TRUE")
	}
	for index, node := range g.Nodes {
		if index > 0 {
			s.Add(joiner)
		}
		node.add(s, at)
	}
	s.Add(")")
}

func (at *place) column(known *record.Field) string {
	if known.Extension != nil && at.joined {
		return database.Column("ext_"+known.Extension.Table, known.StoredIn())
	}
	return known.Expression(at.alias)
}

func (c *condition) add(s *database.Statement, at *place) {
	if c.target.system != nil {
		column := at.column(c.target.system)
		if !c.negated {
			s.Add("(")
			c.test(s, column)
			s.Add(")")
			return
		}
		s.Add("(" + column + " IS NULL OR NOT (")
		c.test(s, column)
		s.Add("))")
		return
	}
	if c.negated {
		s.Add("NOT ")
	}
	s.Add("EXISTS (")
	column := c.source(s, at)
	if c.test != nil {
		s.Add(" AND ")
		c.test(s, column)
	}
	s.Add(")")
}

func (c *condition) source(s *database.Statement, at *place) (column string) {
	switch {
	case c.target.ownerTeam:
		s.Add("SELECT 1 FROM team_memberships otm WHERE otm.user_id = " + database.Column(at.alias, at.entity.OwnerColumn))
		return "otm.team_id"
	case c.target.set:
		return at.plan.set.add(s, at)
	}
	table, column := "custom_field_values", string(c.target.custom.Type.Column())
	if c.target.custom.Type.Column() == field.OptionsColumn {
		table = "custom_field_multi_values"
	}
	s.Add("SELECT 1 FROM "+table+" v WHERE v.record_type = ? AND v.record_id = "+at.alias+".id AND v.field_id = ?", at.entity.Type, c.target.custom.ID)
	return "v." + column
}

func (r *ReferenceSet) add(s *database.Statement, at *place) string {
	if r == nil {
		s.Add("SELECT 1 FROM (SELECT CAST(NULL AS CHAR) AS value_id) tg WHERE FALSE")
		return "tg.value_id"
	}
	s.Add("SELECT 1 FROM "+database.Quote(r.Links)+" tg WHERE tg.record_type = ? AND tg.record_id = "+at.alias+".id", at.entity.Type)
	return "tg." + database.Quote(r.ValueColumn)
}

func (r *related) add(s *database.Statement, at *place) {
	inner := &place{plan: at.plan, entity: r.target, alias: fmt.Sprintf("rel%d", at.depth), depth: at.depth + 1}
	if r.negated {
		s.Add("NOT ")
	}
	s.Add("(")
	for index := range r.relation.Paths {
		if index > 0 {
			s.Add(" OR ")
		}
		s.Add("EXISTS (SELECT 1 FROM ")
		r.link(s, &r.relation.Paths[index], at, inner)
		s.Add(" AND ")
		r.target.Live(s, at.plan.Scope, r.visible, inner.alias)
		s.Add(" AND ")
		r.node.add(s, inner)
		s.Add(")")
	}
	s.Add(")")
}

func (r *related) link(s *database.Statement, path *record.Path, at, inner *place) {
	table, own := database.Quote(r.target.Table)+" "+inner.alias, at.alias+".id"
	link := fmt.Sprintf("lnk%d", at.depth)
	switch path.Kind {
	case record.BelongsTo:
		s.Add(table + " WHERE " + inner.alias + ".id = " + database.Column(at.alias, path.IDColumn))
	case record.HasMany:
		s.Add(table + " WHERE " + database.Column(inner.alias, path.IDColumn) + " = " + own)
	case record.Polymorphic:
		s.Add(table+" WHERE "+inner.alias+".id = "+database.Column(at.alias, path.IDColumn)+" AND "+database.Column(at.alias, path.TypeColumn)+" = ?", r.target.Type)
	case record.PolymorphicMany:
		s.Add(table+" WHERE "+database.Column(inner.alias, path.IDColumn)+" = "+own+" AND "+database.Column(inner.alias, path.TypeColumn)+" = ?", at.entity.Type)
	case record.Linked:
		s.Add(database.Quote(path.Table) + " " + link + " JOIN " + table + " ON " + inner.alias + ".id = " + database.Column(link, path.TargetID) +
			" WHERE " + database.Column(link, path.IDColumn) + " = " + own)
		if path.TypeColumn != "" {
			s.Add(" AND "+database.Column(link, path.TypeColumn)+" = ?", at.entity.Type)
		}
		if path.TargetType != "" {
			s.Add(" AND "+database.Column(link, path.TargetType)+" = ?", r.target.Type)
		}
	case record.Relationship:
		source, reached := path.LinkColumns()
		s.Add("record_relations "+link+" JOIN "+table+" ON "+inner.alias+".id = "+link+"."+reached+
			" WHERE "+link+".relationship_id = ? AND "+link+"."+source+" = "+own, path.Relationship)
	}
}

func (p *Plan) at(joined bool) *place {
	return &place{plan: p, entity: p.Entity, alias: recordAlias, joined: joined}
}

func (p *Plan) from(s *database.Statement) {
	s.Add(" FROM " + database.Quote(p.Entity.Table) + " r")
}

func (p *Plan) join(s *database.Statement) {
	var joined []string
	for index := range p.Entity.Fields {
		side := p.Entity.Fields[index].Extension
		if side == nil || p.Entity.Fields[index].Unavailable || slices.Contains(joined, side.Table) {
			continue
		}
		joined = append(joined, side.Table)
		alias := "ext_" + side.Table
		s.Add(" LEFT JOIN " + database.Quote(side.Table) + " " + alias + " ON " + database.Column(alias, side.RecordColumn) + " = r.id")
	}
}

func (p *Plan) where(s *database.Statement, joined bool) {
	at := p.at(joined)
	s.Add(" WHERE TRUE")
	if p.Entity.DeletedColumn != "" {
		s.Add(" AND " + database.Column(recordAlias, p.Entity.DeletedColumn) + " IS NULL")
	}
	if p.Entity.ArchivedColumn != "" && p.Archived != WithArchived {
		state := " IS NULL"
		if p.Archived == OnlyArchived {
			state = " IS NOT NULL"
		}
		s.Add(" AND " + database.Column(recordAlias, p.Entity.ArchivedColumn) + state)
	}
	p.Entity.Restrict(s, p.Scope, p.Visible, recordAlias)
	for _, node := range p.Filter {
		s.Add(" AND ")
		node.add(s, at)
	}
	if p.search != nil {
		p.search.add(s, at)
	}
}

func (q *search) add(s *database.Statement, at *place) {
	s.Add(" AND (1 = 0")
	matches := like(q.pattern)
	for _, known := range q.columns {
		s.Add(" OR ")
		matches(s, at.column(known))
	}
	if len(q.custom) > 0 {
		s.Add(" OR "+at.alias+".id IN (SELECT sv.record_id FROM custom_field_values sv WHERE sv.record_type = ? AND sv.field_id IN ", at.entity.Type).
			AddList(q.custom).Add(" AND (")
		matches(s, "sv.value_text")
		s.Add(" OR ")
		matches(s, "sv.value_long_text")
		s.Add("))")
	}
	s.Add(")")
}

func (p *Plan) joinSorts(s *database.Statement) {
	for index, order := range p.Sort {
		if order.target.custom == nil {
			continue
		}
		s.Add(fmt.Sprintf(" LEFT JOIN custom_field_values s%[1]d ON s%[1]d.record_type = ? AND s%[1]d.record_id = r.id AND s%[1]d.field_id = ?", index),
			p.Entity.Type, order.target.custom.ID)
		if order.kind == field.Select {
			s.Add(fmt.Sprintf(" LEFT JOIN field_options so%[1]d ON so%[1]d.id = s%[1]d.value_option_id", index))
		}
	}
}

func (p *Plan) order(s *database.Statement, joined bool) {
	at := p.at(joined)
	s.Add(" ORDER BY ")
	for index, order := range p.Sort {
		var expression string
		switch {
		case order.target.system != nil:
			expression = at.column(order.target.system)
		case order.kind == field.Select:
			expression = fmt.Sprintf("so%d.position", index)
		default:
			expression = fmt.Sprintf("s%d.%s", index, order.kind.Column())
		}
		s.Add("(" + expression + " IS NULL) ASC, ")
		if len(order.options) > 0 {
			s.Add("FIELD("+expression+", "+database.Marks(len(order.options))+")", database.Arguments(order.options)...)
		} else {
			s.Add(expression)
		}
		if order.descending {
			s.Add(" DESC, ")
		} else {
			s.Add(" ASC, ")
		}
	}
	s.Add("r.id DESC")
}

func (p *Plan) IDs() *database.Statement { return p.Reading(database.NewStatement("r.id"), nil) }

func (p *Plan) Reading(columns, joins *database.Statement) *database.Statement {
	s := database.NewStatement("SELECT ").Append(columns)
	p.from(s)
	if joins != nil {
		s.Append(joins)
	}
	p.where(s, false)
	return s
}
