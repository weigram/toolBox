package composeManage

import "github.com/egoist/mygo/ui"

// folderIcon is the folder mark used in the sidebar tree, drawn in the color
// of the text around it.
var folderIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024" width="200" height="200">
  <path fill="currentColor" d="M859.5 193H446.939c-1.851-53.25-45.747-96-99.439-96h-183C109.635 97 65 141.635 65 196.5v632c0 54.864 44.635 99.5 99.5 99.5h695c54.864 0 99.5-44.636 99.5-99.5v-536c0-54.865-44.636-99.5-99.5-99.5z m-695-33h183c20.126 0 36.5 16.374 36.5 36.5v28c0 17.397 14.103 31.5 31.5 31.5h444c20.126 0 36.5 16.374 36.5 36.5V321H128V196.5c0-20.126 16.374-36.5 36.5-36.5z m695 705h-695c-20.126 0-36.5-16.374-36.5-36.5V384h768v444.5c0 20.126-16.374 36.5-36.5 36.5z"/>
</svg>`))

// trashIcon is the clear-logs mark: a waste bin, drawn in the surrounding text
// color.
var trashIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024" width="200" height="200">
  <path fill="currentColor" d="M512 838.858c10.89 0 19.732-9.158 19.732-20.43v-490.275c0-11.273-8.842-20.43-19.732-20.43s-19.755 9.157-19.755 20.43v490.275c0 11.272 8.842 20.43 19.755 20.43M629.877 838.813c10.935 0.428 20.138-8.37 20.475-19.688l28.665-489.69c0.427-11.272-8.077-20.745-18.99-21.195-10.935-0.405-20.137 8.415-20.475 19.688l-28.665 489.713c-0.405 11.317 8.1 20.767 18.99 21.172M848.038 185.142h-197.708v-81.653c0-22.545-17.685-40.882-39.51-40.882h-197.64c-21.87 0-39.532 18.338-39.532 40.882v81.653h-197.685c-10.913 0-19.755 9.158-19.755 20.475 0 11.272 8.843 20.407 19.755 20.407h39.577l39.488 653.67c6.367 44.73 35.415 81.72 79.065 81.72h355.793c43.65 0 71.573-37.44 79.088-81.72l39.488-653.67h39.578c10.867 0 19.755-9.135 19.755-20.408 0-11.317-8.888-20.475-19.755-20.475M413.157 103.49h197.64v81.653h-197.64v-81.653zM729.418 879.695c-2.655 21.555-17.73 40.86-39.533 40.86h-355.793c-21.87 0-36.54-19.057-39.532-40.86l-39.532-653.67h513.945l-39.555 653.67zM394.145 838.858c10.89-0.473 19.373-9.9 18.99-21.195l-29.070-489.712c-0.427-11.273-9.585-20.070-20.475-19.665-10.913 0.428-19.463 9.9-19.013 21.173l29.093 489.712c0.36 11.295 9.54 20.070 20.475 19.688z"/>
</svg>`))

// stopIcon is a filled square: stop the service.
var stopIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024"><path fill="currentColor" d="M256 192h512c35.392 0 64 28.608 64 64v512c0 35.392-28.608 64-64 64H256c-35.392 0-64-28.608-64-64V256c0-35.392 28.608-64 64-64z"/></svg>`))

// playIcon is a filled play triangle: start the service.
var playIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024"><path fill="currentColor" d="M102.425742 102.393565v819.148516l614.361387-409.574258z"/><path fill="currentColor" d="M153.622524 102.393565v819.148516l614.361387-409.574258z"/><path fill="currentColor" d="M259.599863 15.871003V834.507551l619.481066-405.478515z"/><path fill="currentColor" d="M261.135767 189.428094l-1.535904 818.636549L875.497154 599.002353z"/><path fill="currentColor" d="M204.819306 102.393565m-102.393564 0a102.393565 102.393565 0 1 0 204.787129 0 102.393565 102.393565 0 1 0-204.787129 0Z"/><path fill="currentColor" d="M819.180694 409.574258c-56.316461 0-102.393565 46.077104-102.393565 102.393565s46.077104 100.345693 102.393565 102.393564c57.852364 2.047871 102.905532-45.053168 102.393564-102.393564-0.511968-56.316461-46.077104-102.393565-102.393564-102.393565zM204.819306 819.148517c-56.316461 0-102.393565 46.077104-102.393564 102.393564s46.077104 100.345693 102.393564 102.393565c53.756621 2.047871 100.857661-45.053168 102.393565-102.393565 1.535903-56.316461-46.077104-102.393565-102.393565-102.393564z"/></svg>`))

// rebuildIcon is a circular arrow: rebuild the service.
var rebuildIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024"><path fill="currentColor" d="M203.946667 700.586667l146.773333-215.466667H248.746667a315.733333 315.733333 0 1 1 106.24 264.533333L301.226667 819.2a404.053333 404.053 0 1 0-140.373334-334.08H56.746667l147.2 215.466667z"/></svg>`))

// forceIcon is a double circular arrow: force-recreate the service.
var forceIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024"><path fill="currentColor" d="M912 520C912 295.04 728.96 112 504 112c-13.504 0-26.832 0.704-40 1.984v80.704c13.136-1.6 26.432-2.688 40-2.688C684.864 192 832 339.136 832 520c0 112.608-57.264 211.808-144 270.832V640h-80v288h288v-80h-150.192C846.448 773.632 912 654.448 912 520z m-736 0c0-112.608 57.264-211.808 144-270.832V400h80V112H112v79.84h150.192C161.552 266.208 96 385.552 96 520 96 744.96 279.04 928 504 928c13.504 0 26.832-0.704 40-1.984v-80.704c-13.136 1.6-26.432 2.688-40 2.688C323.136 848 176 700.864 176 520z"/></svg>`))

// logIcon is the logs mark: lines of text on a page, drawn in the surrounding
// color.
var logIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024"><path fill="currentColor" d="M866 96H158c-35.4 0-64 28.6-64 64v704c0 35.4 28.6 64 64 64h708c35.4 0 64-28.6 64-64V160c0-35.4-28.6-64-64-64z m-14 754H172V174h680v676z M280 300h464v64H280z M280 480h464v64H280z M280 660h300v64H280z"/></svg>`))

// plusIcon is a plus: add a project or a category.
var plusIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="currentColor" d="M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6v2z"/></svg>`))

// refreshIcon is the circular arrow: refresh the running state.
var refreshIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="currentColor" d="M17.65 6.35A7.96 7.96 0 0 0 12 4c-4.42 0-7.99 3.58-7.99 8s3.57 8 7.99 8c3.73 0 6.84-2.55 7.73-6h-2.08A5.99 5.99 0 0 1 12 18c-3.31 0-6-2.69-6-6s2.69-6 6-6c1.66 0 3.14.69 4.22 1.78L13 11h7V4l-2.35 2.35z"/></svg>`))

// fileIcon is a page with a plus: add one compose file.
var fileIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="currentColor" d="M14 2H6c-1.1 0-1.99.9-1.99 2L4 20c0 1.1.89 2 1.99 2H18c1.1 0 2-.9 2-2V8l-6-6zm2 14h-3v3h-2v-3H8v-2h3v-3h2v3h3v2zm-3-7V3.5L18.5 9H13z"/></svg>`))

// folderOpenIcon is an open folder: scan a folder for compose files.
var folderOpenIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="currentColor" d="M20 6h-8l-2-2H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2zm0 12H4V8h16v10z"/></svg>`))

// newFolderIcon is a folder with a plus: make a sidebar category.
var newFolderIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="currentColor" d="M20 6h-8l-2-2H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2zm-1 8h-3v3h-2v-3h-3v-2h3V9h2v3h3v2z"/></svg>`))

// closeIcon is an X: dismiss the chooser.
var closeIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="currentColor" d="M19 6.41L17.59 5 12 10.59 6.41 5 5 6.41 10.59 12 5 17.59 6.41 19 12 13.41 17.59 19 19 17.59 13.41 12z"/></svg>`))
