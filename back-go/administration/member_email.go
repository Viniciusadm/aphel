package administration

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/identity"
	"aphel/mail"
)

func changeEmail(ctx context.Context, id string, expected *time.Time, agent *string, request ChangeMemberEmailRequest) (*readdressedMember, error) {
	member, err := versioned(ctx, id, expected)
	if err != nil {
		return nil, err
	}
	email, valid := identity.ParseEmail(request.Email)
	if !valid {
		return nil, fault.Field("invalid email", "email", invalidAddress)
	}
	var delivery mail.Delivery
	if email != member.Email {
		if member, delivery, err = member.readdress(ctx, agent, email, request); err != nil {
			return nil, err
		}
	}
	if member.Status != invited {
		if delivery, err = identity.SendVerification(ctx, member.ID); err != nil {
			return nil, err
		}
	}
	return &readdressedMember{member, delivery.Link}, nil
}

func (m *Member) readdress(ctx context.Context, agent *string, email string, request ChangeMemberEmailRequest) (*Member, mail.Delivery, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, mail.Delivery{}, err
	}
	if m.Role.admin() && !scope.IsSystem() && scope.RoleKey != access.AdminRole {
		return nil, mail.Delivery{}, fault.New(fault.Forbidden, "admin_member_protected", "only an administrator can change the email of another administrator")
	}
	taken, err := emailExists(ctx, email)
	if err != nil {
		return nil, mail.Delivery{}, err
	}
	if taken {
		return nil, mail.Delivery{}, emailTaken()
	}
	var link string
	payload := map[string]any{"user_id": m.ID, "old_email": m.Email, "new_email": email, "marked_verified": request.MarkVerified}
	err = m.act(ctx, "email_changed", payload, []change.Field{{Field: "email", Old: m.Email, New: email}}, func(ctx context.Context, tx *database.Tx) (err error) {
		if err := m.saveEmail(ctx, tx, email, request.MarkVerified); err != nil || m.Status != invited {
			return err
		}
		link, err = identity.IssueInvitation(ctx, tx, m.ID)
		return err
	})
	if err != nil {
		return nil, mail.Delivery{}, err
	}
	if m.Status == invited {
		delivery, err := deliverInvitation(ctx, email, link)
		if err != nil {
			return nil, delivery, err
		}
		member, err := findMember(ctx, m.ID)
		return member, delivery, err
	}
	notify := request.NotifyPrevious == nil || *request.NotifyPrevious
	event := identity.SecurityEvent{Kind: identity.EmailChanged, Metadata: map[string]any{
		"previous_email": m.Email, "new_email": email, "notify_previous": notify, "marked_verified": request.MarkVerified,
	}}
	if notify {
		event.NewEmail = &identity.EmailChange{Previous: m.Email, New: email}
	}
	member, err := m.reported(ctx, agent, event)
	return member, mail.Delivery{}, err
}
