package claudebridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

const (
	pageTimeout  = 10 * time.Second
	maxPageBytes = 3 << 20
	// shortestParagraph leaves out buttons, captions and dates.
	shortestParagraph = 60
)

var errPrivateAddress = errors.New("the page is not on the public internet")

// notPublic lists what the netip package does not count as private.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), // internet providers, Tailscale
	netip.MustParsePrefix("198.18.0.0/15"), // network tests
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved
	netip.MustParsePrefix("64:ff9b::/96"),  // IPv4 addresses, private ones included
	netip.MustParsePrefix("2002::/16"),     // the same
}

// newPublicWebClient returns a client that refuses this machine and its local network,
// even through a redirect: the addresses come from the web.
func newPublicWebClient() *http.Client {
	dialer := &net.Dialer{Control: refusePrivateAddress}
	return &http.Client{
		Timeout:   pageTimeout,
		Transport: &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true},
	}
}

func refusePrivateAddress(_, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ip := target.Addr().Unmap()
	isNotPublic := slices.ContainsFunc(notPublic, func(network netip.Prefix) bool { return network.Contains(ip) })
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || isNotPublic {
		return errPrivateAddress
	}
	return nil
}

// readParagraphs downloads an HTML page and returns its paragraphs, without its menus
// and scripts.
func readParagraphs(ctx context.Context, browser *http.Client, url string) ([]string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; fact-checker)")
	response, err := browser.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()

	contentType := response.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || response.StatusCode != http.StatusOK || mediaType != "text/html" {
		return nil, fmt.Errorf("not a readable page: status %d, type %q", response.StatusCode, contentType)
	}
	text, err := charset.NewReader(io.LimitReader(response.Body, maxPageBytes), contentType)
	if err != nil {
		return nil, err
	}
	page, err := html.Parse(text)
	if err != nil {
		return nil, err
	}
	var collector paragraphCollector
	collector.visit(page)
	return collector.paragraphs, nil
}

// paragraphCollector walks a page and cuts its text at every block element.
type paragraphCollector struct {
	current    strings.Builder
	paragraphs []string
}

func (c *paragraphCollector) visit(node *html.Node) {
	if node.Type == html.TextNode {
		c.current.WriteString(node.Data)
		return
	}
	switch node.DataAtom {
	case atom.Script, atom.Style, atom.Nav, atom.Footer, atom.Aside, atom.Form, atom.Noscript:
		return
	case atom.Br:
		c.current.WriteByte(' ')
	case atom.P, atom.Li, atom.Td, atom.Th, atom.Dt, atom.Dd, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
		atom.Div, atom.Article, atom.Section, atom.Header, atom.Main, atom.Blockquote, atom.Figcaption, atom.Pre:
		c.endParagraph()
		defer c.endParagraph()
	}
	for child := range node.ChildNodes() {
		c.visit(child)
	}
}

func (c *paragraphCollector) endParagraph() {
	paragraph := strings.Join(strings.Fields(c.current.String()), " ")
	c.current.Reset()
	if utf8.RuneCountInString(paragraph) >= shortestParagraph {
		c.paragraphs = append(c.paragraphs, paragraph)
	}
}
