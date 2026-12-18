package providers

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"muse-app/backend/jav"
)

func TestRoutedProviderKeepsFC2OutOfOrdinaryFallback(t *testing.T) {
	fc2 := &countingProvider{name: "fc2cmadb", meta: &jav.Metadata{Code: "FC2-4970405", Provider: "fc2cmadb"}}
	ordinary := &countingProvider{name: "javbus", meta: &jav.Metadata{Code: "IPX-633", Provider: "javbus"}}
	provider := NewRoutedProvider(fc2, ordinary)

	metadata, err := provider.Lookup(context.Background(), "FC2-4970405")
	if err != nil || metadata == nil || metadata.Provider != "fc2cmadb" {
		t.Fatalf("FC2 metadata=%#v err=%v", metadata, err)
	}
	if got := fc2.calls.Load(); got != 1 {
		t.Fatalf("FC2 calls=%d want=1", got)
	}
	if got := ordinary.calls.Load(); got != 0 {
		t.Fatalf("ordinary calls=%d want=0", got)
	}
}

func TestRoutedProviderUsesOrdinaryForNormalCode(t *testing.T) {
	fc2 := &countingProvider{name: "fc2cmadb", meta: &jav.Metadata{Code: "FC2-4970405", Provider: "fc2cmadb"}}
	ordinary := &countingProvider{name: "javbus", meta: &jav.Metadata{Code: "IPX-633", Provider: "javbus"}}
	provider := NewRoutedProvider(fc2, ordinary)

	metadata, err := provider.Lookup(context.Background(), "IPX-633")
	if err != nil || metadata == nil || metadata.Provider != "javbus" {
		t.Fatalf("ordinary metadata=%#v err=%v", metadata, err)
	}
	if fc2.calls.Load() != 0 || ordinary.calls.Load() != 1 {
		t.Fatalf("calls fc2=%d ordinary=%d", fc2.calls.Load(), ordinary.calls.Load())
	}
}

func TestRoutedProviderReturnsFC2ErrorWithoutFallback(t *testing.T) {
	fc2Err := jav.NewLookupError("provider-auth", http.StatusForbidden, errors.New("session rejected"))
	fc2 := &countingProvider{name: "fc2cmadb", err: fc2Err}
	ordinary := &countingProvider{name: "javbus", meta: &jav.Metadata{Code: "IPX-633", Provider: "javbus"}}
	provider := NewRoutedProvider(fc2, ordinary)

	_, err := provider.Lookup(context.Background(), "FC2-4970405")
	if !errors.Is(err, fc2Err) {
		t.Fatalf("error=%v want=%v", err, fc2Err)
	}
	if ordinary.calls.Load() != 0 {
		t.Fatal("ordinary provider was called after FC2 failure")
	}
}

func TestRoutedProviderDelegatesOrdinaryCoverFallback(t *testing.T) {
	fc2 := &countingProvider{name: "fc2cmadb"}
	primary := &countingProvider{name: "javbus", meta: &jav.Metadata{Code: "SNOS-510", Provider: "javbus"}}
	secondary := &countingProvider{name: "avmoo", meta: &jav.Metadata{
		Code: "SNOS-510", Provider: "avmoo", CoverURL: "https://file.netcdn.space/cover.jpg",
	}}
	provider := NewRoutedProvider(fc2, NewFallbackProvider(primary, secondary))

	metadata, err := provider.LookupCoverFallback(context.Background(), "SNOS-510", "javbus")
	if err != nil || metadata == nil || metadata.Provider != "avmoo" || metadata.CoverURL == "" {
		t.Fatalf("metadata=%#v err=%v", metadata, err)
	}
	if fc2.calls.Load() != 0 || primary.calls.Load() != 0 || secondary.calls.Load() != 1 {
		t.Fatalf("calls fc2=%d primary=%d secondary=%d", fc2.calls.Load(), primary.calls.Load(), secondary.calls.Load())
	}
}

func TestRoutedProviderDoesNotCoverFallbackForFC2(t *testing.T) {
	fc2 := &countingProvider{name: "fc2cmadb"}
	primary := &countingProvider{name: "javbus"}
	secondary := &countingProvider{name: "avmoo", meta: &jav.Metadata{Code: "FC2-4970405", Provider: "avmoo"}}
	provider := NewRoutedProvider(fc2, NewFallbackProvider(primary, secondary))

	metadata, err := provider.LookupCoverFallback(context.Background(), "FC2-4970405", "fc2cmadb")
	if err == nil || metadata != nil {
		t.Fatalf("metadata=%#v err=%v, want no FC2 cover fallback", metadata, err)
	}
	if primary.calls.Load() != 0 || secondary.calls.Load() != 0 {
		t.Fatalf("ordinary providers called for FC2: primary=%d secondary=%d", primary.calls.Load(), secondary.calls.Load())
	}
}

func TestIsFC2CodeVariants(t *testing.T) {
	for _, code := range []string{"FC2-4970405", "fc2_ppv_4970405", "FC2PPV4970405"} {
		if !isFC2Code(code) {
			t.Fatalf("isFC2Code(%q)=false", code)
		}
	}
	if isFC2Code("FC-2-4970405") {
		t.Fatal("FC-2 should not be treated as FC2")
	}
}
