// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package runtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSanitizeUpstreamError_ClassifiesTimeoutsAndCancellation(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	target := srv.URL + "/things?api_key=super-secret"

	do := func(ctx context.Context, client *http.Client) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			t.Fatal("expected transport error")
		}
		return err
	}

	deadlineCtx, cancelDeadline := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancelDeadline()
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"context deadline", do(deadlineCtx, http.DefaultClient), http.StatusGatewayTimeout, "upstream_timeout"},
		{"client timeout", do(context.Background(), &http.Client{Timeout: 20 * time.Millisecond}), http.StatusGatewayTimeout, "upstream_timeout"},
		{"canceled", do(canceledCtx, http.DefaultClient), StatusClientClosedRequest, "request_canceled"},
		{"other", errors.New(`Get "` + target + `": dial tcp: refused`), http.StatusBadGateway, "upstream_request_failed"},
	}
	for _, tc := range cases {
		sanitized := SanitizeUpstreamError(tc.err)
		var te *ToolError
		if !errors.As(sanitized, &te) || te.Status != tc.status || te.Code != tc.code {
			t.Errorf("%s: got %#v, want status %d code %s", tc.name, sanitized, tc.status, tc.code)
			continue
		}
		res, _ := HandleError(sanitized)
		if strings.Contains(res.Text, "super-secret") || strings.Contains(res.Text, srv.URL) {
			t.Errorf("%s: error leaked request URL: %s", tc.name, res.Text)
		}
		if !errors.Is(sanitized, tc.err) {
			t.Errorf("%s: cause not preserved", tc.name)
		}
	}
}
