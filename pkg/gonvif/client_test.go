package gonvif

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"github.com/eyetowers/gowsdl/soap"

	device "github.com/eyetowers/gonvif/pkg/generated/onvif/www_onvif_org/ver10/device/wsdl"
)

func TestSanitizeServiceURLUsesConfiguredOrigin(t *testing.T) {
	// Given.
	const base = "https://camera.example:8443/proxy/"
	for _, test := range []struct {
		name       string
		advertised string
		want       string
	}{
		{"absolute address", "http://device.example/onvif/services?mode=status#fragment", "https://camera.example:8443/onvif/services?mode=status"},
		{"repeated leading slashes", "http://device.example//onvif/ptz", "https://camera.example:8443//onvif/ptz"},
		{"relative escaped path and query", "onvif%2Fptz?mode=a%2Bb", "https://camera.example:8443/proxy/onvif%2Fptz?mode=a%2Bb"},
		{"empty path and query", "http://device.example?", "https://camera.example:8443/?"},
	} {
		t.Run(test.name, func(t *testing.T) {
			// When.
			got, err := sanitizeServiceURL(base, test.advertised)

			// Then.
			if err != nil {
				t.Fatalf("sanitizing service URL: %v", err)
			}
			if got != test.want {
				t.Errorf("sanitized service URL = %q, want %q", got, test.want)
			}
		})
	}
}

func TestHTTPOrigin(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{"http://Cam.example:80/onvif", "http://cam.example:80"},
		{"http://cam.example/onvif", "http://cam.example:80"},
		{"https://cam.example/onvif", "https://cam.example:443"},
		{"http://cam.example:443/onvif", "http://cam.example:443"},
		{"http://[::1]:80/onvif", "http://[::1]:80"},
		{"http://[0:0::1]/onvif", "http://[::1]:80"},
	} {
		t.Run(test.input, func(t *testing.T) {
			// Given.
			u, err := url.Parse(test.input)
			if err != nil {
				t.Fatalf("parsing test URL: %v", err)
			}

			// When.
			got := httpOrigin(u)

			// Then.
			if got != test.want {
				t.Errorf("origin = %q, want %q", got, test.want)
			}
		})
	}
}

func TestSOAPClientsRejectCrossOriginRedirects(t *testing.T) {
	// Given.
	defaultHTTP := http.DefaultClient
	defaultRedirect := reflect.ValueOf(defaultHTTP.CheckRedirect).Pointer()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("cross-origin redirect target was contacted")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(target.Close)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(origin.Close)

	for _, test := range []struct {
		name          string
		authenticated bool
		verbose       bool
	}{
		{name: "unauthenticated"},
		{name: "authenticated", authenticated: true},
		{name: "verbose unauthenticated", verbose: true},
		{name: "verbose authenticated", authenticated: true, verbose: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			// Given.
			var client *soap.Client
			if test.authenticated {
				client = AuthorizedSOAPClient(origin.URL, "", "", test.verbose, 0)
			} else {
				client = UnauthorizedSOAPClient(origin.URL, test.verbose)
			}
			service := device.NewDevice(client)

			// When.
			_, err := service.GetServicesContext(t.Context(), &device.GetServices{})

			// Then.
			if !errors.Is(err, errCrossOriginRedirect) {
				t.Fatalf("expected a cross-origin redirect error, got %v", err)
			}
		})
	}
	if http.DefaultClient != defaultHTTP || reflect.ValueOf(defaultHTTP.CheckRedirect).Pointer() != defaultRedirect {
		t.Error("SOAP clients changed the default HTTP client's redirect policy")
	}
}

func TestSOAPClientFollowsSameOriginRedirect(t *testing.T) {
	// Given.
	mux := http.NewServeMux()
	mux.HandleFunc("/device_service", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/services", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/services", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("redirect changed the SOAP request method to %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/soap+xml")
		_, err := io.WriteString(w, `<Envelope xmlns="http://www.w3.org/2003/05/soap-envelope"><Body>`+
			`<GetServicesResponse xmlns="http://www.onvif.org/ver10/device/wsdl"/></Body></Envelope>`)
		if err != nil {
			t.Errorf("writing SOAP response: %v", err)
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	service := device.NewDevice(UnauthorizedSOAPClient(server.URL+"/device_service", false))

	// When.
	_, err := service.GetServicesContext(t.Context(), &device.GetServices{})

	// Then.
	if err != nil {
		t.Fatalf("expected the same-origin redirect to succeed, got %v", err)
	}
}
