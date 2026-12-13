package publication

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
)

func printPublication(server string, data map[string]any) {
	rev := cmdutil.AsMap(data["revision"])
	source := cmdutil.AsMap(data["source"])
	title := text(rev["title"])
	if title == "" {
		title = "Publication"
	}
	canonical := publicURL(data["canonicalUrl"])
	page := publicURL(rev["sourcePageUrl"])
	output.KVWithTitle([]output.KVPair{
		{Key: "ID", Value: text(data["id"])},
		{Key: "Type", Value: text(data["publicationType"])},
		{Key: "Source", Value: text(source["name"])},
		{Key: "Organization", Value: text(source["organizationLevel"]), SkipEmpty: true},
		{Key: "Author", Value: text(rev["author"]), SkipEmpty: true},
		{Key: "Category", Value: distinct(rev["category"], rev["title"]), SkipEmpty: true},
		{Key: "Published", Value: text(rev["publishedAt"]).String(), SkipEmpty: true},
		{Key: "Source updated", Value: text(rev["updatedAtSource"]).String(), SkipEmpty: true},
		{Key: "Summary", Value: distinct(rev["summary"], rev["bodyText"]), SkipEmpty: true},
		{Key: "URL", Value: canonical, SkipEmpty: true},
		{Key: "Source page", Value: distinct(page, canonical), SkipEmpty: true},
	}, title.String())

	if body, _ := rev["bodyText"].(string); strings.TrimSpace(body) != "" {
		fmt.Println()
		for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
			fmt.Println(output.Literal(strings.TrimSuffix(line, "\r")))
		}
	}
	objects := cmdutil.RowsFromAny(rev["objects"])
	if len(objects) > 0 {
		fmt.Println()
		output.Bold(fmt.Sprintf("  Publication files (%d)", len(objects)))
	}
	for i, object := range objects {
		printObject(i+1, server, object)
	}
}

func text(value any) output.Literal {
	s, _ := value.(string)
	return output.Literal(s)
}

func distinct(value, other any) output.Literal {
	if text(value) == text(other) {
		return ""
	}
	return text(value)
}

func printObject(number int, server string, object map[string]any) {
	name := text(object["filename"]).String()
	if strings.TrimSpace(name) == "" {
		name = text(object["altText"]).String()
	}
	kind := text(object["kind"]).String()
	if strings.TrimSpace(name) == "" {
		name = kind
	}
	fmt.Println()
	output.Bold(fmt.Sprintf("%d. %s", number, name))
	if name != kind {
		fmt.Printf("%s · ", kind)
	}
	fmt.Printf("%s bytes · %s\n", output.FormatCellPlain(object["size"]), text(object["status"]))
	if mime := text(object["contentType"]); mime != "" {
		output.Dim(mime.String())
	}
	// Let the terminal soft-wrap a single copyable URL. The archived sourceUrl
	// can refer to a different resource and is never a download fallback.
	if link := objectURL(server, object); link != "" {
		fmt.Println(link)
	} else {
		output.Dim("File link unavailable")
	}
}

var objectPath = regexp.MustCompile(`^/api/publications/objects/[a-z_]+/[a-f0-9]{64}$`)

func objectURL(server string, object map[string]any) string {
	link, _ := object["url"].(string)
	if strings.HasPrefix(link, "/") {
		if !objectPath.MatchString(link) || link != fmt.Sprintf("/api/publications/objects/%s/%s", object["kind"], object["sha256"]) {
			return ""
		}
		// The generated client's server already includes any escaped base path.
		link = strings.TrimRight(server, "/") + link
	}
	return publicURL(link)
}

func publicURL(value any) string {
	raw, _ := value.(string)
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		strings.Contains(raw, "\\") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 || output.Literal(raw).String() != raw {
		return ""
	}
	clean := path.Clean(u.Path)
	if strings.Contains(clean, "/api/calendar-feeds/") || strings.Contains(clean, "/api/workspace/") {
		return ""
	}
	return raw
}
