package runtime

import (
	"reflect"
	"testing"
)

func TestParseTailscaleServeRoutes(t *testing.T) {
	input := []byte(`{
		"TCP": {"443": {"HTTPS": true}, "22": {"TCPForward": "127.0.0.1:22"}},
		"Web": {"workstation.example.ts.net:443": {"Handlers": {
			"/": {"Proxy": "http://127.0.0.1:8080"},
			"/files": {"Path": "/Users/test/Public"}
		}}},
		"AllowFunnel": {"workstation.example.ts.net:443": true}
	}`)
	got, err := parseTailscaleServe(input)
	if err != nil {
		t.Fatal(err)
	}
	want := ServeStatus{State: "active", Routes: []ServeRoute{
		{URL: ":22", Target: "127.0.0.1:22", Protocol: "TCP", Exposure: "Tailnet"},
		{URL: "https://workstation.example.ts.net:443/", Target: "http://127.0.0.1:8080", Protocol: "HTTPS", Exposure: "Public funnel"},
		{URL: "https://workstation.example.ts.net:443/files", Target: "/Users/test/Public", Protocol: "HTTPS", Exposure: "Public funnel"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseTailscaleServe = %+v, want %+v", got, want)
	}
}

func TestParseTailscaleServeEmptyAndInvalid(t *testing.T) {
	got, err := parseTailscaleServe([]byte(`{}`))
	if err != nil || got.State != "empty" || got.Routes == nil || len(got.Routes) != 0 {
		t.Fatalf("empty status = %+v, %v", got, err)
	}
	if _, err := parseTailscaleServe([]byte(`not JSON`)); err == nil {
		t.Fatal("invalid Serve status accepted")
	}
}
