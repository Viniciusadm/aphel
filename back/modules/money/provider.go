package money

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"aphel/fault"

	"github.com/shopspring/decimal"
)

const (
	frankfurterURL = "https://api.frankfurter.app"
	providerAgent  = "Aphel-Money/1.0"
	longestAnswer  = 1 << 20
	mostRedirects  = 3
)

var providerClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, TLSHandshakeTimeout: 5 * time.Second,
	},
	CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		if len(via) > mostRedirects {
			return errors.New("too many redirects")
		}
		return nil
	},
}

func (s *providerSettings) address() string {
	if s.Provider != frankfurter {
		return ""
	}
	written := ""
	if s.URL != nil {
		written = strings.TrimRight(strings.TrimSpace(*s.URL), "/")
	}
	return cmp.Or(written, frankfurterURL)
}

func unavailable(format string, arguments ...any) error {
	return fault.Newf(fault.Unavailable, "exchange_rate_provider_unavailable", format, arguments...)
}

func fetchRate(ctx context.Context, address, base, currency string) (decimal.Decimal, error) {
	none := decimal.Decimal{}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/latest?"+url.Values{"from": {currency}, "to": {base}}.Encode(), nil)
	if err != nil {
		return none, unavailable("could not reach the exchange rate provider")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", providerAgent)
	response, err := providerClient.Do(request)
	if err != nil {
		var waiting net.Error
		if errors.As(err, &waiting) && waiting.Timeout() {
			return none, unavailable("the exchange rate provider did not answer in time")
		}
		return none, unavailable("could not reach the exchange rate provider")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return none, unavailable("the exchange rate provider answered %s for %s", response.Status, currency)
	}
	var answer struct {
		Rates map[string]json.RawMessage `json:"rates"`
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, longestAnswer))
	if err != nil || json.Unmarshal(content, &answer) != nil {
		return none, unavailable("the exchange rate provider sent an invalid answer")
	}
	rate, err := decimal.NewFromString(strings.Trim(string(answer.Rates[base]), `"`))
	if err != nil {
		return none, unavailable("the exchange rate provider has no rate from %s to %s", currency, base)
	}
	return rate, nil
}
