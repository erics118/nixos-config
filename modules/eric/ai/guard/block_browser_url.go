package main

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

// the Google apps that hold the user's mail, calendar, and documents, and gmail.com, which redirects to mail
var blockedHosts = []string{"mail.google.com", "calendar.google.com", "drive.google.com", "docs.google.com", "gmail.com", "www.gmail.com"}

// keep Claude in Chrome off blockedHosts: a navigate, or a navigate inside a browser_batch.
// a page reached by a click or by script is not seen here
func blockBrowserURL(h *hook) decision {
	urls := []string{h.str("url")}
	var batch struct {
		Actions []struct {
			Name  string
			Input struct {
				URL string `json:"url"`
			}
		}
	}
	_ = json.Unmarshal(h.rawInput, &batch)
	for _, a := range batch.Actions {
		if a.Name == "navigate" {
			urls = append(urls, a.Input.URL)
		}
	}
	for _, u := range urls {
		if host := urlHost(u); slices.Contains(blockedHosts, host) {
			return deny("Claude in Chrome never opens " + host + ", which holds the user's mail, calendar, or documents. Ask the user for what you need from it.")
		}
	}
	return decision{}
}

// urlHost is the lowercased host of u, which navigate also takes without a scheme.
// a trailing dot names the same host, so it is dropped
func urlHost(u string) string {
	if !strings.Contains(u, "://") {
		u = "https://" + u
	}
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(p.Hostname()), ".")
}
