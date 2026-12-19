package nodeadmin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type fixedPublicCIDProber struct {
	capabilities per.CommunicationCapabilities
	err          error
}

func (p fixedPublicCIDProber) ProbePublicCID(_ context.Context, contentCID string) (per.CommunicationCapabilities, error) {
	result := p.capabilities
	result.ContentCID = contentCID
	return result, p.err
}

type fixedPublicBlockFetcher struct {
	content []byte
	err     error
	calls   int
}

func (f *fixedPublicBlockFetcher) GetBlock(context.Context, string) ([]byte, error) {
	f.calls++
	return append([]byte(nil), f.content...), f.err
}

func TestAdminPublicCIDProviderDiscoveryReportsDistinctStages(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "provider-discovery"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	contentCID, err := per.ContentCID([]byte("discovery target"))
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{cfg: Config{
		Store: store, AdminToken: strings.Repeat("a", 48),
		PublicCIDProber: fixedPublicCIDProber{capabilities: per.CommunicationCapabilities{
			ObservedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Minute),
			IPFSProviderRecords:    3,
			ProviderRecordPeers:    []peer.ID{"provider-a", "provider-bitswap", "provider-per"},
			ReachableProviders:     2,
			ReachableProviderPeers: []peer.ID{"provider-bitswap", "provider-per"},
			BitswapProviders:       []peer.ID{"provider-bitswap"},
			PERProviders:           []peer.ID{"provider-per"},
			GlobalDiscovery:        true,
			GlobalExchange:         true,
		}},
	}}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/blocks/"+contentCID+"/providers", nil)
	request.Header.Set("Authorization", "Bearer "+server.cfg.AdminToken)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("provider lookup status=%d body=%s", response.Code, response.Body.String())
	}
	for _, want := range []string{contentCID, "\"provider_record_count\":3", "\"reachable_provider_count\":2", peer.ID("provider-bitswap").String()} {
		if !strings.Contains(response.Body.String(), want) {
			t.Fatalf("provider lookup omitted %q: %s", want, response.Body.String())
		}
	}
}

func TestAdminRemoteBlockRetrievalVerifiesAndPinsCID(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "remote-retrieval"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload := []byte("block recovered from a remote public Bitswap provider")
	contentCID, err := per.ContentCID(payload)
	if err != nil {
		t.Fatal(err)
	}
	fetcher := &fixedPublicBlockFetcher{content: payload}
	server := &Server{cfg: Config{Store: store, AdminToken: strings.Repeat("b", 48), PublicBlockFetcher: fetcher}}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/blocks/"+contentCID+"/retrieve", nil)
	request.Header.Set("Authorization", "Bearer "+server.cfg.AdminToken)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("remote retrieval status=%d body=%s", response.Code, response.Body.String())
	}
	stored, err := store.GetPublicBlock(context.Background(), contentCID)
	if err != nil {
		t.Fatalf("retrieved block was not stored: %v", err)
	}
	if string(stored) != string(payload) || fetcher.calls != 1 {
		t.Fatalf("stored=%q fetch calls=%d", stored, fetcher.calls)
	}
	if !strings.Contains(response.Body.String(), "\"retrieved\":true") ||
		!strings.Contains(response.Body.String(), "public_amino_dht+native_bitswap") {
		t.Fatalf("response does not identify verified network retrieval: %s", response.Body.String())
	}
}

func TestAdminPublicRetrievalNeverFetchesPrivateCID(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "private-retrieval"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	privateCID, err := store.PutPrivateBlock(context.Background(), per.RootCID("root:private-test"), "secret", []byte("private payload"))
	if err != nil {
		t.Fatal(err)
	}
	fetcher := &fixedPublicBlockFetcher{content: []byte("must not be requested")}
	server := &Server{cfg: Config{Store: store, AdminToken: strings.Repeat("c", 48), PublicBlockFetcher: fetcher}}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/blocks/"+privateCID+"/retrieve", nil)
	request.Header.Set("Authorization", "Bearer "+server.cfg.AdminToken)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("private retrieval status=%d body=%s", response.Code, response.Body.String())
	}
	if fetcher.calls != 0 {
		t.Fatalf("private CID reached public fetcher %d times", fetcher.calls)
	}
}

func TestAdminRemoteBlockRetrievalRejectsCIDMismatchWithoutPersisting(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "mismatched-retrieval"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	requestedCID, err := per.ContentCID([]byte("requested content"))
	if err != nil {
		t.Fatal(err)
	}
	fetcher := &fixedPublicBlockFetcher{content: []byte("different content")}
	server := &Server{cfg: Config{Store: store, AdminToken: strings.Repeat("d", 48), PublicBlockFetcher: fetcher}}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/blocks/"+requestedCID+"/retrieve", nil)
	request.Header.Set("Authorization", "Bearer "+server.cfg.AdminToken)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("mismatched retrieval status=%d body=%s", response.Code, response.Body.String())
	}
	if exists, err := store.HasBlock(context.Background(), requestedCID); err != nil || exists {
		t.Fatalf("mismatched payload persisted: exists=%t err=%v", exists, err)
	}
	if fetcher.calls != 1 {
		t.Fatalf("fetch calls=%d, want 1", fetcher.calls)
	}
}
