package channels

import (
	"context"

	"aphel/contracts/messaging"
	"aphel/fault"
	"aphel/module"
)

func WebhookURL(baseURL, channelID string) string {
	return trimSlashes(baseURL) + "/api/v1/public/messaging/channels/" + channelID + "/webhook"
}

func All(ctx context.Context) ([]*messaging.Channel, error) {
	declared, err := module.Extensions[*messaging.Channel](ctx)
	if err != nil {
		return nil, err
	}
	contributed, err := module.Contributions(ctx, messaging.ChannelPoint)
	if err != nil {
		return nil, err
	}
	for index := range contributed {
		if channel := fromPlugin(ctx, &contributed[index]); channel != nil {
			declared = append(declared, channel)
		}
	}
	return declared, nil
}

func Find(ctx context.Context, key string) (*messaging.Channel, error) {
	known, err := All(ctx)
	if err != nil {
		return nil, err
	}
	for _, channel := range known {
		if channel.Key() == key {
			return channel, nil
		}
	}
	return nil, nil
}

func Require(ctx context.Context, key string) (*messaging.Channel, error) {
	channel, err := Find(ctx, key)
	if err == nil && channel == nil {
		err = fault.New(fault.Conflict, messaging.CodeProviderUnavailable, "messaging provider "+key+" is unavailable")
	}
	return channel, err
}
