package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/notifications"
	"aphel/fault"
	"aphel/identity"
	"aphel/jobs"
	"aphel/organization"
	"aphel/text"
	"aphel/webpush"
)

const (
	longestEndpoint  = 1024
	longestUserAgent = 255
	longestPushTitle = 120
	longestPushBody  = 180
	pushIcon         = "icon/192"
	refusedPush      = "invalid push subscription"
)

type pushKey struct {
	PublicKey string `json:"public_key"`
}

type SubscribeRequest struct {
	Endpoint string           `json:"endpoint"`
	Keys     SubscriptionKeys `json:"keys"`
}

type SubscriptionKeys struct {
	Key    string `json:"p256dh"`
	Secret string `json:"auth"`
}

type UnsubscribeRequest struct {
	Endpoint string `json:"endpoint"`
}

type subscription struct {
	id string
	webpush.Target
}

func publicKey(ctx context.Context) (*pushKey, error) {
	key, err := webpush.InstallationKey(ctx)
	if err != nil {
		return nil, err
	}
	return &pushKey{key.Public()}, nil
}

func (r SubscribeRequest) target() (webpush.Target, error) {
	tidy := func(written string) string { return strings.TrimRight(strings.TrimSpace(written), "=") }
	target := webpush.Target{Endpoint: strings.TrimSpace(r.Endpoint), Key: tidy(r.Keys.Key), Secret: tidy(r.Keys.Secret)}
	var problems fault.Problems
	switch {
	case target.Endpoint == "" || len(target.Endpoint) > longestEndpoint:
		problems.Check("endpoint", fmt.Sprintf("must have between 1 and %d characters", longestEndpoint))
	case !webpush.KnownService(target.Endpoint):
		problems.Check("endpoint", "must be an https URL of a known push service")
	}
	if webpush.Length(target.Key) != webpush.PublicKeyLength {
		problems.Check("keys.p256dh", "must be an uncompressed P-256 public key in base64url")
	}
	if webpush.Length(target.Secret) != webpush.SecretLength {
		problems.Check("keys.auth", "must be a 16-byte secret in base64url")
	}
	return target, problems.Failure(refusedPush)
}

func subscribe(ctx context.Context, request SubscribeRequest) error {
	target, err := request.target()
	if err != nil {
		return err
	}
	if _, err := webpush.InstallationKey(ctx); err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	var agent *string
	if written := identity.ClientOf(ctx).Agent; written != nil && strings.TrimSpace(*written) != "" {
		tidied := text.Cut(strings.TrimSpace(*written), longestUserAgent)
		agent = &tidied
	}
	return saveSubscription(ctx, scope.UserID, identity.SessionOf(ctx), target, agent)
}

func unsubscribe(ctx context.Context, endpoint string) error {
	if endpoint = strings.TrimSpace(endpoint); endpoint == "" {
		return fault.Field(refusedPush, "endpoint", "is required")
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	return removeEndpoint(ctx, scope.UserID, endpoint)
}

type pushContent struct {
	Title string  `json:"title"`
	Body  *string `json:"body"`
	URL   string  `json:"url"`
	Tag   string  `json:"tag"`
	App   string  `json:"app"`
	Icon  *string `json:"icon"`
}

func shorten(written string, longest int) string {
	written = strings.TrimSpace(written)
	if len([]rune(written)) <= longest {
		return written
	}
	return string([]rune(written)[:longest-1]) + "…"
}

func contentOf(view *notifications.View) pushContent {
	content := pushContent{Title: shorten(view.Title, longestPushTitle), URL: "/", Tag: view.ID}
	if view.Body != nil {
		if body := shorten(*view.Body, longestPushBody); body != "" {
			content.Body = &body
		}
	}
	if view.Link != nil && strings.HasPrefix(*view.Link, "/") && !strings.HasPrefix(*view.Link, "//") {
		content.URL = *view.Link
	}
	return content
}

func deliverPush(ctx context.Context, job jobs.Reserved) error {
	found, err := jobNotification(ctx, job)
	if err != nil || found == nil {
		return err
	}
	targets, err := findSubscriptions(ctx, found.userID)
	if err != nil || len(targets) == 0 {
		return err
	}
	claimed, err := claimPush(ctx, found.ID)
	if err != nil || !claimed {
		return err
	}
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return err
	}
	message := contentOf(&found.View)
	message.App, message.Icon = settings.Profile.ProductName(), organization.ImagePath(pushIcon, settings.Profile.Icon)
	content, err := json.Marshal(message)
	if err != nil {
		return err
	}
	delivered, err := push(ctx, targets, settings.BaseURL(), content)
	if err != nil {
		return err
	}
	if !delivered {
		if err := releasePush(ctx, found.ID); err != nil {
			return err
		}
		return fault.New(fault.Internal, "", "web push delivery failed for every subscription")
	}
	return nil
}

func push(ctx context.Context, targets []subscription, address string, content []byte) (bool, error) {
	key, err := webpush.InstallationKey(ctx)
	if err != nil {
		return false, err
	}
	var delivered, gone []string
	failed := false
	for _, target := range targets {
		result, err := key.Send(ctx, target.Target, address, content)
		switch result {
		case webpush.Delivered:
			delivered = append(delivered, target.id)
		case webpush.Gone:
			gone = append(gone, target.id)
		default:
			failed = true
			slog.WarnContext(ctx, "web push delivery failed", "subscription_id", target.id, "error", err)
		}
	}
	if err := settleSubscriptions(ctx, delivered, gone, clock.Now()); err != nil {
		return false, err
	}
	return len(delivered) > 0 || !failed, nil
}
