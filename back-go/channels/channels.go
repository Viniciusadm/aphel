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

func contributed(ctx context.Context, declared []*messaging.Channel) ([]*messaging.Channel, error) {
	contributions, err := module.Contributions(ctx, messaging.ChannelPoint)
	if err != nil {
		return nil, err
	}
	for index := range contributions {
		if channel := fromPlugin(ctx, &contributions[index]); channel != nil {
			declared = append(declared, channel)
		}
	}
	return declared, nil
}

func All(ctx context.Context) ([]*messaging.Channel, error) {
	declared, err := module.Extensions[*messaging.Channel](ctx)
	if err != nil {
		return nil, err
	}
	return contributed(ctx, declared)
}

func Compiled(ctx context.Context) ([]*messaging.Channel, error) {
	declared, err := module.AllExtensions[*messaging.Channel](ctx)
	if err != nil {
		return nil, err
	}
	return contributed(ctx, declared)
}

func Unavailable(key string) error {
	return fault.New(fault.Conflict, messaging.CodeProviderUnavailable, "messaging provider "+key+" is unavailable")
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
		err = Unavailable(key)
	}
	return channel, err
}
