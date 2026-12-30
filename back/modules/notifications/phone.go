package notifications

import (
	"context"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/contracts/notifications"
	"aphel/fault"
	"aphel/jobs"
	"aphel/mailtext"
	"aphel/module"
	"aphel/organization"
)

type Phone struct {
	Phone     *string `json:"phone"`
	Available bool    `json:"available"`
}

type SavePhoneRequest struct {
	Phone *string `json:"phone"`
}

func ownPhone(ctx context.Context) (*Phone, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	answer := &Phone{}
	messenger, found, err := module.Provider[notifications.Messenger](ctx)
	if err != nil {
		return nil, err
	}
	if found {
		if answer.Available, err = messenger.Ready(ctx); err != nil {
			slog.WarnContext(ctx, "could not check the messaging channel", "error", err)
		}
	}
	answer.Phone, err = findPhone(ctx, scope.UserID)
	return answer, err
}

func savePhone(ctx context.Context, request SavePhoneRequest) (*Phone, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	phone := ""
	if request.Phone != nil && strings.TrimSpace(*request.Phone) != "" {
		if phone = mailtext.Phone(*request.Phone); phone == "" {
			return nil, fault.Field("invalid phone", "phone", "use the international format, such as +55 61 99999-0000")
		}
	}
	if err := storePhone(ctx, scope.UserID, phone); err != nil {
		return nil, err
	}
	return ownPhone(ctx)
}

func deliverMessage(ctx context.Context, job jobs.Reserved) error {
	found, err := jobNotification(ctx, job)
	if err != nil || found == nil {
		return err
	}
	phone, err := findPhone(ctx, found.userID)
	if err != nil || phone == nil {
		return err
	}
	messenger, available, err := module.Provider[notifications.Messenger](ctx)
	if err != nil || !available {
		return err
	}
	if ready, err := messenger.Ready(ctx); err != nil || !ready {
		return err
	}
	link := found.Link
	if link != nil && strings.HasPrefix(*link, "/") {
		settings, err := organization.Configuration(ctx)
		if err != nil {
			return err
		}
		address := settings.AppLink(*link)
		link = &address
	}
	return messenger.Send(ctx, *phone, found.Title, found.Body, link)
}
