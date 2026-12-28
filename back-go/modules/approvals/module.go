package approvals

import (
	"context"
	"net/http"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/approvals"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/notifications"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/payload"
	"aphel/record"
)

const manage access.Permission = "approvals.manage"

var deal = change.PublicResource{Key: crm.Deal, Schema: "DealResponse"}

func notice(kind string) notifications.Definition {
	return notifications.Definition{Kind: kind, Channels: notifications.Channels, EmailByDefault: true, PushByDefault: true}
}

var Module = module.Module{
	Key:         "approvals",
	Name:        "Approvals",
	Description: "Approval policies (record type, moment, condition, sequential steps), approval requests with decisions and the approval gate of record changes",
	Tables:      []string{"approval_policies", "approval_policy_steps", "approval_request_approvers", "approval_requests"},
	Contracts:   []module.Contract{approvals.Contract},
	Permissions: []access.Definition{{Permission: manage, Roles: []string{"admin"}}},
	Migrations:  []module.Migration{{Version: 1, Description: "create approvals", File: "0001_create_approvals.sql"}},
	Routes:      routes,
	Consumers:   []outbox.Consumer{{Name: cleanupConsumer, Accepts: isDeletion, Consume: cleanUp}},
	Jobs:        map[string]jobs.Handler{overdueJob: flagOverdue},
	Schedules:   []jobs.Schedule{{Kind: overdueJob, Cron: "0 */10 * * * *", MaxAttempts: 1}},
	Public: []change.PublicEvent{
		{Type: eventRequested, Resource: deal, Description: "An approval was requested for the deal (stage change or on demand)"},
		{Type: approvals.EventApproved, Resource: deal, Description: "Every step of an approval request of the deal was approved"},
		{Type: approvals.EventRejected, Resource: deal, Description: "An approval request of the deal was rejected"},
		{Type: approvals.EventCancelled, Resource: deal, Description: "An approval request of the deal was cancelled"},
	},
	Extensions: slices.Concat([]any{
		gate{}, approvals.RequirementSource(configured), configuration.Section(section), notices, texts,
		notice(noticeRequested), notice(noticeDecided), notice(noticeOverdue), requestApproval,
		&record.Hooks{Priority: 10, Validating: guard},
	}, triggers, operations),
}

type policiesQuery struct {
	RecordType *string `query:"record_type"`
	Active     *bool   `query:"active"`
}

type ordering struct {
	_   payload.Strict
	IDs []string `json:"ids"`
}

type shownMoment struct {
	Moment      approvals.Moment       `json:"moment"`
	Label       string                 `json:"label"`
	Target      approvals.MomentTarget `json:"target"`
	RecordTypes *[]string              `json:"record_types"`
}

func routes(r *httpapi.Group) {
	policyRoutes(r)
	r.Get("/approval-moments", func(w http.ResponseWriter, r *http.Request) error {
		known, err := moments(r.Context())
		shown := make([]shownMoment, len(known))
		for index, one := range known {
			shown[index] = shownMoment{Moment: one.Moment, Label: one.Label, Target: one.Target}
			if one.RecordTypes != nil {
				shown[index].RecordTypes = &known[index].RecordTypes
			}
		}
		return httpapi.Respond(w, http.StatusOK)(shown, err)
	})
	r.Get("/approval-requests", func(w http.ResponseWriter, r *http.Request) error {
		asked, err := httpapi.CheckedQuery[requestsQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := listRequests(r.Context(), &asked, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/approval-requests", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[submission](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(submitRequest(r.Context(), &sent))
	})
	r.Get("/approval-requests/pending-count", func(w http.ResponseWriter, r *http.Request) error {
		scope, err := access.From(r.Context())
		if err != nil {
			return err
		}
		count, err := pendingCount(r.Context(), scope.UserID)
		return httpapi.Respond(w, http.StatusOK)(map[string]int{"count": count}, err)
	})
	r.Get("/approval-requests/{request_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(getRequest(r.Context(), r.PathValue("request_id")))
	})
	for verb, work := range map[string]func(context.Context, string, *deciding) (*shownRequest, error){
		"approve": deciderOf(approved), "reject": deciderOf(rejected), "cancel": cancelRequest, "revoke": revokeRequest,
	} {
		r.Post("/approval-requests/{request_id}/"+verb, func(w http.ResponseWriter, r *http.Request) error {
			sent, err := httpapi.Body[deciding](w, r)
			if err != nil {
				return err
			}
			return httpapi.Respond(w, http.StatusOK)(work(r.Context(), r.PathValue("request_id"), &sent))
		})
	}
}

func policyRoutes(r *httpapi.Group) {
	r.Get("/approval-policies", func(w http.ResponseWriter, r *http.Request) error {
		asked, err := httpapi.Query[policiesQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := listPolicies(r.Context(), httpapi.Trimmed(asked.RecordType), asked.Active)
		if err != nil {
			return err
		}
		from := min(page.Offset(), len(found))
		return httpapi.AnswerPage(w, page, len(found), found[from:min(from+page.Size, len(found))])
	})
	r.Post("/approval-policies", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[sentPolicy](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createPolicy(r.Context(), &sent))
	})
	r.Put("/approval-policies/order", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[ordering](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(reorder(r.Context(), sent.IDs))
	})
	r.Get("/approval-policies/{policy_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(loadPolicy(r.Context(), r.PathValue("policy_id")))
	})
	r.Patch("/approval-policies/{policy_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		sent, err := httpapi.Body[sentPolicy](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updatePolicy(r.Context(), r.PathValue("policy_id"), &sent, expected))
	})
	r.Delete("/approval-policies/{policy_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		return httpapi.Done(w, deletePolicy(r.Context(), r.PathValue("policy_id"), expected))
	})
}
