package bus

import (
	"strings"

	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
)

func serviceLabel(service *openapi.BusOperatingServiceSchema) string {
	parts := []string{string(service.DayType)}
	if service.Season != nil {
		switch *service.Season {
		case "summer":
			parts = append(parts, "Summer break")
		case "winter":
			parts = append(parts, "Winter break")
		case "term":
			parts = append(parts, "In term")
		}
	}
	if service.Kind != nil {
		switch *service.Kind {
		case "makeup":
			parts = append(parts, "Makeup workday")
		case "holiday":
			parts = append(parts, "Holiday")
		}
	}
	return strings.Join(parts, " · ")
}

func tripNotes(info *openapi.BusTripInfoSchema) string {
	if info == nil {
		return ""
	}
	var notes []string
	if info.Extra {
		notes = append(notes, "Extra service")
	} else if info.Added {
		notes = append(notes, "New departure")
	}
	if info.Via != nil && *info.Via != "" {
		notes = append(notes, *info.Via)
	}
	if len(notes) == 0 {
		return ""
	}
	return "  " + strings.Join(notes, " · ")
}

func allRoutesSuspended(service *openapi.BusOperatingServiceSchema, routes map[int]timetableRoute) bool {
	off := make(map[int]bool)
	for _, table := range service.Tables {
		if table.Pattern == "off" {
			for _, id := range table.RouteIds {
				off[id] = true
			}
		}
	}
	for id := range routes {
		if !off[id] {
			return false
		}
	}
	return len(routes) > 0
}

func renderServiceSources(service *openapi.BusOperatingServiceSchema, routes map[int]timetableRoute) {
	for _, table := range service.Tables {
		for _, id := range table.RouteIds {
			if _, ok := routes[id]; !ok {
				continue
			}
			if table.Pattern == "off" {
				renderSource(table.Title+" (suspended)", nil, table.Url)
			} else {
				renderSource(table.Title, table.Boarding, table.Url)
			}
			break
		}
	}
}

func renderSource(title string, boarding *string, url string) {
	if boarding != nil && *boarding != "" {
		output.Dim("  " + *boarding)
	}
	if title != "" || url != "" {
		output.Dim("  " + strings.TrimSpace(title+"  "+url))
	}
}
