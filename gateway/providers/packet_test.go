package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The list in the shape packet.ai's docs give (2026-12-27; not read from the
// host): what is known of a model is under "hai".
const packetList = `{"object":"list","data":[
 {"id":"vendor-ready","name":"Ready","hai":{"type":"base","context_length":1000000,"supports_lora":false,"status":"ready"}},
 {"id":"vendor-loading","name":"Loading","hai":{"type":"base","context_length":32768,"status":"starting"}},
 {"id":"a-silent","hai":{"type":"adapter"}}]}`

func TestPacketListsTheModelsReadyNow(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		auth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, packetList)
	}))
	defer srv.Close()
	p := Provider{ID: VendorPacket, API: APIChat, Base: srv.URL + "/v1", Key: "hai_tf-x"}
	list, err := readerFor(p).ListModels(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer hai_tf-x" {
		t.Errorf("Authorization %q", auth)
	}
	if len(list) != 2 || list[0].ID != "a-silent" || list[0].Name != "a-silent" || list[1].ID != "vendor-ready" || list[1].Name != "Ready" || list[1].Context != 1_000_000 || !list[1].NoPrice {
		t.Fatalf("list: %+v", list)
	}
}

func TestPacketKeyInTheEnvironment(t *testing.T) {
	for _, k := range vendorKeys() {
		t.Setenv(k.keyVar, "")
	}
	for _, v := range []string{"AI_GATEWAY_BASE_URL", "ANTHROPIC_API_KEY", "GROK_API_KEY", "MEMDOOR_VENDOR", "MEMDOOR_MODEL_CONTEXT", "PACKET_AI_BASE_URL"} {
		t.Setenv(v, "")
	}
	if p, ok := FindProvider(VendorPacket); !ok || p.Connected() || p.Base != packetDefaultBase || !p.BuiltIn {
		t.Fatalf("without a key: %+v %v", p, ok)
	}
	t.Setenv("PACKET_AI_API_KEY", "hai_tf-x")
	t.Setenv("MEMDOOR_MODEL", "vendor-ready")
	if p, _ := FindProvider(VendorPacket); !p.Connected() || p.KeySource != "env PACKET_AI_API_KEY" {
		t.Fatalf("with a key: %+v", p)
	}
	re, ok, why := VendorEngine()
	if !ok || re.Vendor != VendorPacket || re.Endpoint != packetDefaultBase || re.APIKey != "hai_tf-x" || re.CtxLen != packetDefaultContext {
		t.Fatalf("engine: %+v %v %s", re, ok, why)
	}
	if id := providerOfEngine(&re); id != VendorPacket {
		t.Errorf("provider of the engine: %q", id)
	}
}
