package common

import "github.com/egoist/mygo/ui"

func icon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	IconDashboard = icon(`<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`)
	IconScreen    = icon(`<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8"/><path d="M12 17v4"/>`)
	IconCamera    = icon(`<path d="M3 8a2 2 0 0 1 2-2h2l1.5-2h7L17 6h2a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><circle cx="12" cy="12.5" r="3.5"/>`)
	IconGallery   = icon(`<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="m21 15-4.5-4.5L7 20"/>`)
	IconLogs      = icon(`<path d="m4 17 6-6-6-6"/><path d="M12 19h8"/>`)
	IconFirmware  = icon(`<rect x="6" y="6" width="12" height="12" rx="2"/><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4"/>`)
	IconSettings  = icon(`<path d="M4 6h8M16 6h4M4 12h2M10 12h10M4 18h12M20 18h0"/><circle cx="14" cy="6" r="2"/><circle cx="8" cy="12" r="2"/><circle cx="18" cy="18" r="2"/>`)
	IconRefresh   = icon(`<path d="M21 12a9 9 0 1 1-3-6.7"/><path d="M21 3v6h-6"/>`)
	IconPower     = icon(`<path d="M12 2v10"/><path d="M6.4 5.6a8 8 0 1 0 11.2 0"/>`)
	IconLeft      = icon(`<path d="m14 6-6 6 6 6"/>`)
	IconRight     = icon(`<path d="m10 6 6 6-6 6"/>`)
	IconEnter     = icon(`<path d="M20 5v6a3 3 0 0 1-3 3H5"/><path d="m9 10-4 4 4 4"/>`)
	IconSave      = icon(`<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"/><path d="M17 21v-8H7v8"/><path d="M7 3v5h8"/>`)
	IconCopy      = icon(`<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>`)
	IconFolder    = icon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	IconTrash     = icon(`<path d="M3 6h18"/><path d="M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><path d="M10 11v6M14 11v6"/>`)
	IconPlay      = icon(`<path d="M7 4.5v15l13-7.5z"/>`)
	IconPause     = icon(`<rect x="6" y="4" width="4" height="16" rx="1"/><rect x="14" y="4" width="4" height="16" rx="1"/>`)
	IconUsb       = icon(`<path d="M12 20V7"/><path d="m8 11 4-4 4 4"/><circle cx="12" cy="21" r="1"/><path d="M5 14l3-2v4z"/><rect x="16" y="11" width="4" height="4" rx="1"/>`)
	IconThermo    = icon(`<path d="M14 14.8V5a2 2 0 1 0-4 0v9.8a4 4 0 1 0 4 0z"/>`)
	IconSDCard    = icon(`<path d="M7 3h9a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2V9z"/><path d="M9 7v3M12 7v3M15 7v3"/>`)
	IconImage     = icon(`<rect x="3" y="5" width="18" height="14" rx="2"/><circle cx="8.5" cy="10" r="1.5"/><path d="m21 16-5-5L5 19"/>`)
	IconAlert     = icon(`<path d="M10.3 3.6 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.6a2 2 0 0 0-3.4 0z"/><path d="M12 9v4"/><path d="M12 17h.01"/>`)
	IconCheck     = icon(`<path d="m4 12.5 5 5L20 6.5"/>`)
	IconClose     = icon(`<path d="m6 6 12 12M18 6 6 18"/>`)
	IconClock     = icon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`)
	IconExternal  = icon(`<path d="M14 3h7v7"/><path d="M21 3l-9 9"/><path d="M19 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h6"/>`)
	IconDownload  = icon(`<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M5 21h14"/>`)
	IconUpload    = icon(`<path d="M12 21V9"/><path d="m7 14 5-5 5 5"/><path d="M5 3h14"/>`)
	IconChevron   = icon(`<path d="m9 6 6 6-6 6"/>`)
	IconDot       = icon(`<circle cx="12" cy="12" r="5" fill="currentColor" stroke="none"/>`)
)
