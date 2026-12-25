package claudebridge

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestReadParagraphsKeepsOnlyTheArticle(t *testing.T) {
	const first = "Le taux d'exécution des mesures d'éloignement atteint dix pour cent en 2022."
	const second = "La Cour des comptes propose de simplifier le contentieux de l'éloignement."
	const table = "Taux d'exécution des mesures d'éloignement : 2021 2022 7,9 %"
	server := httptest.NewServer(servePage(`<html><head><script>var menu = "` + first + `"</script></head><body>
<nav><p>Accueil, politique, économie, international, sport, culture, météo, vidéos</p></nav>
<aside><p>À lire aussi : les dix articles les plus partagés de la semaine sur notre site</p></aside>
<form><p>Indiquez votre adresse pour recevoir chaque matin notre lettre d'information</p></form>
<div>` + first + `<p>La <b>Cour des comptes</b> propose de
 simplifier le contentieux de l'éloignement.</p></div>
<p>Trop court</p>
<section>` + first + `</section><blockquote>` + second + `</blockquote><h4>` + first + `</h4>
<table><tr><th>Année</th><td>Taux d'exécution des mesures d'éloignement : 2021<br>2022<br/>7,9 %</td></tr></table>
<footer><p>Mentions légales, conditions générales d'utilisation, plan du site, contact</p></footer>
<noscript><p>Activez JavaScript dans votre navigateur pour profiter de toutes nos pages</p></noscript></body></html>`))
	t.Cleanup(server.Close)

	got, err := readParagraphs(t.Context(), server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{first, second, first, second, first, table}; !slices.Equal(got, want) {
		t.Errorf("paragraphs = %q, want %q", got, want)
	}
}

func TestReadParagraphsDecodesOldPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		_, _ = w.Write([]byte("<p>Le ch\xf4mage a baiss\xe9 de deux points entre 2017 et 2022 selon l'Insee, en France.</p>"))
	}))
	t.Cleanup(server.Close)

	got, err := readParagraphs(t.Context(), server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Le chômage a baissé de deux points entre 2017 et 2022 selon l'Insee, en France."}; !slices.Equal(got, want) {
		t.Errorf("paragraphs = %q, want %q", got, want)
	}
}

func TestReadParagraphsStopsReadingAHugePage(t *testing.T) {
	const paragraph = "<p>Le chômage a baissé de deux points entre 2017 et 2022 selon l'Insee, en France.</p>"
	server := httptest.NewServer(servePage(paragraph + strings.Repeat(" ", maxPageBytes) + paragraph))
	t.Cleanup(server.Close)

	got, err := readParagraphs(t.Context(), server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Errorf("%d paragraphs read, want only the one within the limit", len(got))
	}
}

func TestReadParagraphsRefusesWhatIsNotAnArticle(t *testing.T) {
	const content = "<p>Cette page n'existe pas ou plus, essayez la recherche ou retournez à l'accueil.</p>"
	tests := []struct {
		name        string
		status      int
		contentType string
	}{
		{name: "error page", status: http.StatusNotFound, contentType: "text/html"},
		{name: "other file", status: http.StatusOK, contentType: "application/pdf"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(content))
			}))
			t.Cleanup(server.Close)

			if got, err := readParagraphs(t.Context(), server.Client(), server.URL); err == nil {
				t.Errorf("paragraphs = %q, want an error", got)
			}
		})
	}
}

func TestPublicWebClientRefusesThisMachine(t *testing.T) {
	server := httptest.NewServer(servePage("<p>secret</p>"))
	t.Cleanup(server.Close)

	if _, err := readParagraphs(t.Context(), newPublicWebClient(), server.URL); !errors.Is(err, errPrivateAddress) {
		t.Errorf("error = %v, want errPrivateAddress", err)
	}
}

func TestPublicWebClientLeavesTimeToReadTheOtherPages(t *testing.T) {
	if timeout := newPublicWebClient().Timeout; timeout <= 0 || timeout > SearchTimeout/maxSearchAttempts {
		t.Errorf("one page may take %s, which a slow one could use up", timeout)
	}
}

func TestRefusePrivateAddress(t *testing.T) {
	tests := []struct {
		address string
		refused bool
	}{
		{"127.0.0.1:80", true},
		{"[::1]:80", true},
		{"[::ffff:127.0.0.1]:80", true},
		{"192.168.1.1:443", true},
		{"169.254.169.254:80", true},
		{"100.100.1.1:80", true},
		{"0.0.0.0:80", true},
		{"198.18.0.1:80", true},
		{"240.0.0.1:80", true},
		{"[64:ff9b::7f00:1]:80", true},
		{"[2002:7f00:1::]:80", true},
		{"93.184.216.34:443", false},
		{"[2606:4700::1111]:443", false},
	}
	for _, tt := range tests {
		t.Run(tt.address, func(t *testing.T) {
			if err := refusePrivateAddress("tcp", tt.address, nil); (err != nil) != tt.refused {
				t.Errorf("error = %v, want refused = %t", err, tt.refused)
			}
		})
	}
}
