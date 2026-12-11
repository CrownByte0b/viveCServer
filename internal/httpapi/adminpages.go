package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"log/slog"
	"net/http"
	"strings"

	"github.com/AquilaIgnis/viveCServer/assets"
	"github.com/AquilaIgnis/viveCServer/internal/version"
)

// assetCacheControl is as aggressive as it is only because the paths carry a content digest: a
// stale copy can never be served against markup that did not ship with it.
const assetCacheControl = "public, max-age=31536000, immutable"

type setupPageData struct {
	CSRFToken string
	Email     string
	Error     string
}

type loginPageData struct {
	CSRFToken string
	Email     string
	Error     string
	Message   string
}

type adminDeviceView struct {
	ID         string
	Name       string
	Platform   string
	CreatedAt  string
	LastSeenAt string
	RevokedAt  string
	Active     bool
}

// adminNotebookView is one notebook on the dashboard. The client-generated opaque id is never
// displayed, but a row submits it back when the operator acts on that exact notebook. The timestamp
// is what tells two notebooks with the same name apart on screen.
type adminNotebookView struct {
	ID        string
	Name      string
	UpdatedAt string

	// Closed is whether the notebook is off the app's rail. Only ever shown on the synced list: a
	// cloud-hosted notebook is closed by definition, and saying so on every row of that group would
	// be a badge that carries no information.
	Closed bool
}

type dashboardPageData struct {
	Email                 string
	CreatedAt             string
	Storage               string
	ActiveDeviceCount     int
	DeviceCount           int
	RevokedDeviceCount    int
	Devices               []adminDeviceView
	NotebookCount         int64
	Notebooks             []adminNotebookView
	HiddenNotebookCount   int64
	CloudNotebookCount    int64
	CloudNotebooks        []adminNotebookView
	HiddenCloudCount      int64
	TabNotebookCount      int64
	ArchivedNotebookCount int64
	ArchivedNotebooks     []adminNotebookView
	HiddenArchivedCount   int64
	SelectedTab           string
	CSRFToken             string
}

type adminErrorPageData struct {
	Title   string
	Message string
}

var (
	setupTemplate          = template.Must(template.New("setup").Parse(setupPageHTML))
	loginTemplate          = template.Must(template.New("login").Parse(loginPageHTML))
	adminDashboardTemplate = template.Must(template.New("dashboard").Parse(dashboardPageHTML))
	adminErrorTemplate     = template.Must(template.New("error").Parse(errorPageHTML))
)

func (application adminApplication) renderSetup(w http.ResponseWriter, statusCode int, data setupPageData) {
	application.writeAdminPage(w, statusCode, setupTemplate, data)
}

func (application adminApplication) renderLogin(w http.ResponseWriter, statusCode int, data loginPageData) {
	application.writeAdminPage(w, statusCode, loginTemplate, data)
}

func (application adminApplication) writeAdminPage(w http.ResponseWriter, statusCode int, pageTemplate *template.Template, data any) {
	var body bytes.Buffer
	if err := pageTemplate.Execute(&body, data); err != nil {
		application.logger.Error("rendering an admin page failed", slog.Any("error", err))
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	if _, err := w.Write(body.Bytes()); err != nil {
		application.logger.Debug("writing an admin page failed", "error", err)
	}
}

func (application adminApplication) handleStylesheet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", assetCacheControl)
	_, _ = w.Write([]byte(adminStylesheet))
}

func (application adminApplication) handleAdminScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", assetCacheControl)
	_, _ = w.Write([]byte(adminScript))
}

// handleIcon serves one of the embedded drawings.
//
// One handler for both rather than one each: they differ only in their bytes, and the path a
// request arrived on is already the whole of the routing decision.
func (application adminApplication) handleIcon(icon adminIcon) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", icon.contentType)
		w.Header().Set("Cache-Control", assetCacheControl)
		_, _ = w.Write(icon.content)
	}
}

// The admin assets are served under a path containing a digest of what they hold.
//
// A fixed path plus a cache lifetime is a trap for an upgradeable product: the pages are no-store,
// so a rebuilt server sends new markup immediately, while the browser keeps answering the old
// stylesheet out of cache. New class names against an old stylesheet is not a subtle degradation --
// it is an unstyled page, and it lasts until the cache entry expires. The digest makes that
// impossible: changed content is a changed URL, which cannot be in any cache yet.
var (
	adminStylesheetPath = contentAddressedPath("admin", "css", adminStylesheet)
	adminScriptPath     = contentAddressedPath("admin", "js", adminScript)
)

// adminIcon is one embedded image and the digest-carrying path it is served from.
type adminIcon struct {
	Path        string
	contentType string
	content     []byte
}

// The notebook icons, which are drawings rather than the typographic glyphs the rest of the panel
// uses. A notebook is the thing this server exists to hold, so the two rows that name one say which
// kind it is in a picture: `notebookIcon` for a notebook the devices still have, `cloudNotebookIcon`
// for one only this server does.
//
// Served as files and referenced with <img>, not inlined into the markup. A dashboard lists up to
// 250 notebooks (maxDashboardNotebooks), and inlining would put a full copy of the drawing in the
// page once per row -- hundreds of kilobytes of identical markup, rebuilt on every load, against
// one immutably cached request.
//
// Being a separate document is also why they carry their own colours instead of inheriting
// `currentColor`: CSS does not cross into an <img>. That is a fair trade for artwork that is
// deliberately multi-coloured, and it is why the tile tints below were matched to the drawings
// rather than the other way round.
var (
	notebookIcon      = mustLoadIcon("notebook_regular.svg", "notebook")
	cloudNotebookIcon = mustLoadIcon("cloud-notebook.svg", "cloud-notebook")
)

// appLogo is the Vive Notes app icon: the brand mark on every page and the tab's favicon. It is the
// real artwork from vivenotes.net rather than a lettered tile, so the panel reads as part of the app
// it serves. One 128px file covers both, the largest it is drawn being 64px on a 2x display.
var appLogo = mustLoadIcon("vivenotes-logo.png", "vivenotes-logo")

// mustLoadIcon reads one image at startup and panics if it is not there.
//
// A panic during package initialisation rather than an error at request time: the file is compiled
// into this binary, so a missing one is a build that should never have been produced, and the only
// honest moment to say so is before the server claims to be listening.
func mustLoadIcon(fileName string, servedName string) adminIcon {
	content, err := assets.Files.ReadFile(fileName)
	if err != nil {
		panic("admin icon " + fileName + " is not embedded: " + err.Error())
	}
	extension, contentType := "svg", "image/svg+xml; charset=utf-8"
	if strings.HasSuffix(fileName, ".png") {
		extension, contentType = "png", "image/png"
	}
	return adminIcon{
		Path:        contentAddressedPath(servedName, extension, string(content)),
		contentType: contentType,
		content:     content,
	}
}

func contentAddressedPath(name string, extension string, content string) string {
	digest := sha256.Sum256([]byte(content))
	return "/assets/" + name + "." + hex.EncodeToString(digest[:6]) + "." + extension
}

var pageHead = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="dark">
  <meta name="theme-color" content="#0e1013">
  <link rel="icon" type="image/png" href="` + appLogo.Path + `">
  <link rel="stylesheet" href="` + adminStylesheetPath + `">
`

// inkStroke is the hand-drawn line vivenotes.net draws under its headline, in the orange the
// notebook drawings also use. It is the panel's one ornament, and it goes under page titles only.
// Inline rather than an <img> so the stylesheet can colour it; it stretches to whatever width the
// title has, and the non-scaling stroke keeps the line equally heavy under "Sign in" and under a
// long title.
const inkStroke = `<svg class="ink-stroke" viewBox="0 0 372 22" preserveAspectRatio="none" aria-hidden="true" focusable="false"><path d="M4 15C61 7 129 5 196 8c58 3 118 9 172 3" vector-effect="non-scaling-stroke"/></svg>`

// authBrand is the lockup at the top of every signed-out page: the app's icon, its name, and which
// part of it this is. Not a link, since a signed-out visitor has nowhere else here to go.
var authBrand = `<div class="auth-brand"><img src="` + appLogo.Path + `" alt="" width="44" height="44"><div><strong>Vive Notes</strong><span>Community server</span></div></div>`

// deviceGlyph is a tablet with a pen writing on it, the pairing the app icon draws. It is drawn in
// currentColor, so an active device's tile is azure and a revoked one's is grey. Inline, unlike the
// notebook drawings: one person has a handful of devices, not the hundreds of rows a notebook list
// can reach.
const deviceGlyph = `<svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" focusable="false"><rect x="3" y="3" width="13" height="17.5" rx="2.2"/><path class="glyph-halo" d="M18.86 4.66 20.74 6.14 11.9 17.36 9.4 18.6 10.02 15.88Z"/><path d="M18.86 4.66 20.74 6.14 11.9 17.36 9.4 18.6 10.02 15.88Z"/></svg>`

var setupPageHTML = pageHead + `<title>Set up viveCServer</title>
</head>
<body class="centered-page">
  <main class="auth-shell">
    ` + authBrand + `
    <h1><span class="inked">Set up your server` + inkStroke + `</span></h1>
    <p class="lede">Create the owner account. Setup closes permanently after this step.</p>
    {{if .Error}}<div class="notice error" role="alert">{{.Error}}</div>{{end}}
    <form method="post" action="/setup" class="stacked-form">
      <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
      <label>Email
        <input type="email" name="email" value="{{.Email}}" autocomplete="email" required autofocus>
      </label>
      <label>Password
        <input type="password" name="password" minlength="8" maxlength="1024" autocomplete="new-password" required>
        <span class="field-hint">At least 8 characters. Stored as an Argon2id hash.</span>
      </label>
      <label>Confirm password
        <input type="password" name="password_confirmation" minlength="8" maxlength="1024" autocomplete="new-password" required>
      </label>
      <button type="submit">Create owner account</button>
    </form>
    <p class="security-note">Your notes remain opaque to this server.</p>
  </main>
</body>
</html>`

var loginPageHTML = pageHead + `<title>Sign in · viveCServer</title>
</head>
<body class="centered-page">
  <main class="auth-shell">
    ` + authBrand + `
    <h1><span class="inked">Sign in` + inkStroke + `</span></h1>
    <p class="lede">Manage the devices and notebooks that sync to this server.</p>
    {{if .Message}}<div class="notice success" role="status">{{.Message}}</div>{{end}}
    {{if .Error}}<div class="notice error" role="alert">{{.Error}}</div>{{end}}
    <form method="post" action="/login" class="stacked-form">
      <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
      <label>Email
        <input type="email" name="email" value="{{.Email}}" autocomplete="email" required autofocus>
      </label>
      <label>Password
        <input type="password" name="password" autocomplete="current-password" required>
      </label>
      <button type="submit">Sign in</button>
    </form>
  </main>
</body>
</html>`

var dashboardPageHTML = pageHead + `<title>Admin · viveCServer</title>
  <script src="` + adminScriptPath + `" defer></script>
</head>
<body>
  <header class="topbar">
    <!-- Both numbers sit with the name because they are part of what this server is called when an
         operator reports something about it. They are two separate questions -- which build is
         running, and which device/sync contract that build answers -- so they are two tags rather
         than one string: most releases move only the first, and a single number would hide that.
         Only on the signed-in panel: the login page is served to anyone who reaches the port, and
         what an unauthenticated visitor learns there should not include which build to look up
         known problems for. -->
    <div class="topbar-identity">
      <a class="brand" href="/admin"><img src="` + appLogo.Path + `" alt="" width="32" height="32"><span class="brand-name">Vive Notes</span><span class="brand-product">Community server</span></a>
      <span class="version-tag"><span class="visually-hidden">Server version </span>v` + version.Current + `</span>
      <span class="version-tag">sync API ` + version.OpenApi + `</span>
    </div>
    <form method="post" action="/logout">
      <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
      <button type="submit" class="button-secondary button-small">Sign out</button>
    </form>
  </header>
  <main class="dashboard">
    <section class="overview">
      <div class="overview-title">
        <h1><span class="inked">Your sync server` + inkStroke + `</span></h1>
        <p class="lede">Notebooks from every device signed in as <strong>{{.Email}}</strong> sync here.</p>
      </div>
      <!-- Three figures on the page itself rather than three cards: they are one line of facts about
           one server, and a row of identical tiles made them look like a product's dashboard. -->
      <dl class="ledger" aria-label="Server statistics">
        <div><dt>Active devices</dt><dd>{{.ActiveDeviceCount}}<small> of {{.DeviceCount}}</small></dd></div>
        <div><dt>Attachments</dt><dd>{{.Storage}}</dd></div>
        <div><dt>Owner since</dt><dd>{{.CreatedAt}}</dd></div>
      </dl>
    </section>
    <section class="panel" id="contents">
      <div class="panel-heading tabbed">
        <!-- Real links, not scripted buttons. Without the script they still work: the server reads
             ?tab= and renders the same page with the other panel showing. -->
        <nav class="tab-strip" data-tab-strip aria-label="Server contents">
          <a class="tab{{if eq .SelectedTab "devices"}} is-selected{{end}}" href="/admin?tab=devices" data-tab="devices"{{if eq .SelectedTab "devices"}} aria-current="page"{{end}}>Devices <span class="count-badge">{{.DeviceCount}}</span></a>
          <a class="tab{{if eq .SelectedTab "notebooks"}} is-selected{{end}}" href="/admin?tab=notebooks" data-tab="notebooks"{{if eq .SelectedTab "notebooks"}} aria-current="page"{{end}}>Notebooks <span class="count-badge">{{.TabNotebookCount}}</span></a>
          <a class="tab{{if eq .SelectedTab "archived"}} is-selected{{end}}" href="/admin?tab=archived" data-tab="archived"{{if eq .SelectedTab "archived"}} aria-current="page"{{end}}>Archived <span class="count-badge">{{.ArchivedNotebookCount}}</span></a>
        </nav>
        <div class="panel-actions" data-panel="devices"{{if ne .SelectedTab "devices"}} hidden{{end}}>
          {{if .RevokedDeviceCount}}
          <form method="post" action="/admin/devices/remove-revoked">
            <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
            <button type="submit" class="button-secondary button-small">Remove {{.RevokedDeviceCount}} revoked</button>
          </form>
          {{end}}
        </div>
      </div>
      <div data-panel="devices"{{if ne .SelectedTab "devices"}} hidden{{end}}>
      {{if .Devices}}
      <div class="record-list">
        {{range .Devices}}
        <article class="record-row" id="device-{{.ID}}">
          <div class="record-icon device{{if not .Active}} revoked{{end}}" aria-hidden="true">` + deviceGlyph + `</div>
          <div class="record-main">
            <div class="record-title"><strong>{{.Name}}</strong>{{if .Active}}<span class="record-state active">Active</span>{{else}}<span class="record-state">Revoked</span>{{end}}</div>
            <p>{{if .Platform}}{{.Platform}}, last seen{{else}}Last seen{{end}} {{.LastSeenAt}}</p>
            <small>Registered {{.CreatedAt}}{{if .RevokedAt}}, revoked {{.RevokedAt}}{{end}}</small>
          </div>
          {{if .Active}}
          <form method="post" action="/admin/devices/{{.ID}}/rename" class="device-rename">
            <input type="hidden" name="csrf_token" value="{{$.CSRFToken}}">
            <label class="visually-hidden" for="rename-{{.ID}}">Name for this device</label>
            <input id="rename-{{.ID}}" type="text" name="name" value="{{.Name}}" maxlength="128" required>
            <button type="submit" class="button-secondary">Rename</button>
          </form>
          <form method="post" action="/admin/devices/{{.ID}}/revoke">
            <input type="hidden" name="csrf_token" value="{{$.CSRFToken}}">
            <button type="submit" class="button-danger">Revoke</button>
          </form>
          {{else}}
          <form method="post" action="/admin/devices/{{.ID}}/remove">
            <input type="hidden" name="csrf_token" value="{{$.CSRFToken}}">
            <button type="submit" class="button-danger">Remove</button>
          </form>
          {{end}}
        </article>
        {{end}}
      </div>
      {{else}}
      <div class="empty-state"><h3>No devices yet</h3><p>Connect viveNotes to the sync port to register the first device.</p></div>
      {{end}}
      </div>
      <div data-panel="notebooks"{{if ne .SelectedTab "notebooks"}} hidden{{end}}>
      {{if or .Notebooks .CloudNotebooks}}
      <!-- Two groups under one tab, divided by where the contents are rather than by what they are.
           A heading appears only for a group that has something in it: with nothing on the cloud
           there is nothing to divide, and a lone "Synced" label above every list would be a
           distinction the operator cannot act on. -->
      {{if .Notebooks}}
      <div class="list-divider">
        <h3>Synced <span class="count-badge">{{.NotebookCount}}</span></h3>
        <p>Held here and on the devices.</p>
      </div>
      <div class="record-list">
        {{range .Notebooks}}
        <article class="record-row">
          <div class="record-icon notebook"><img src="` + notebookIcon.Path + `" alt="" width="16" height="16"></div>
          <div class="record-main">
            <div class="record-title"><strong>{{.Name}}</strong>{{if .Closed}}<span class="record-state">Closed</span>{{end}}</div>
            <p>Last changed {{.UpdatedAt}}</p>
          </div>
        </article>
        {{end}}
      </div>
      {{if .HiddenNotebookCount}}<p class="list-note">{{.HiddenNotebookCount}} more not shown.</p>{{end}}
      {{end}}
      {{if .CloudNotebooks}}
      <div class="list-divider">
        <h3>On cloud <span class="count-badge">{{.CloudNotebookCount}}</span></h3>
        <p>This server holds the only copy. The devices keep the sections and pages and download the contents on demand </p>
      </div>
      <div class="record-list">
        {{range .CloudNotebooks}}
        <article class="record-row">
          <div class="record-icon cloud"><img src="` + cloudNotebookIcon.Path + `" alt="" width="16" height="16"></div>
          <div class="record-main">
            <div class="record-title"><strong>{{.Name}}</strong><span class="record-state">On cloud</span></div>
            <p>Last changed {{.UpdatedAt}}</p>
          </div>
          <form method="post" action="/admin/notebooks/stop-hosting" class="archive-delete" data-confirm-message="Delete this notebook from the account?
	This server holds the only copy ">
            <input type="hidden" name="csrf_token" value="{{$.CSRFToken}}">
            <input type="hidden" name="notebook_id" value="{{.ID}}">
            <button type="submit" class="button-danger">Delete</button>
          </form>
        </article>
        {{end}}
      </div>
      {{if .HiddenCloudCount}}<p class="list-note">{{.HiddenCloudCount}} more not shown.</p>{{end}}
      {{end}}
      {{else}}
      <div class="empty-state"><h3>No notebooks yet</h3><p>Notebooks appear here once a device syncs them to this server.</p></div>
      {{end}}
      </div>
      <div data-panel="archived"{{if ne .SelectedTab "archived"}} hidden{{end}}>
      {{if .ArchivedNotebooks}}
      <div class="record-list">
        {{range .ArchivedNotebooks}}
        <article class="record-row">
          <!-- The synced notebook's own drawing, greyed: an archived notebook is the same notebook,
               no longer on any device, so it gets the same picture rather than a stand-in glyph. -->
          <div class="record-icon archived"><img src="` + notebookIcon.Path + `" alt="" width="16" height="16"></div>
          <div class="record-main">
            <div class="record-title"><strong>{{.Name}}</strong><span class="record-state">Archived</span></div>
            <p>Archived {{.UpdatedAt}}</p>
          </div>
          <form method="post" action="/admin/notebooks/delete" class="archive-delete" data-confirm-message="Permanently delete this archived notebook and all of its contents? Every device drops its copy the next time it connects. This cannot be undone.">
            <input type="hidden" name="csrf_token" value="{{$.CSRFToken}}">
            <input type="hidden" name="notebook_id" value="{{.ID}}">
            <button type="submit" class="button-danger">Permanently delete</button>
          </form>
        </article>
        {{end}}
      </div>
      {{if .HiddenArchivedCount}}<p class="list-note">{{.HiddenArchivedCount}} more not shown.</p>{{end}}
      {{else}}
      <div class="empty-state"><h3>No archived notebooks</h3><p>Notebooks deleted by a synced client are retained here until you delete them for good.</p></div>
      {{end}}
      </div>
    </section>
    <section class="panel live-log-panel" aria-labelledby="live-log-title">
      <div class="panel-heading">
        <h2 id="live-log-title">Live server logs</h2>
        <div class="log-actions">
          <span id="live-log-status" class="log-status connecting"><span></span> Connecting</span>
          <button id="clear-live-logs" type="button" class="button-secondary button-small">Clear</button>
        </div>
      </div>
      <div id="live-log-output" class="log-output" role="log" aria-live="polite" aria-relevant="additions">
        <p class="log-empty">Waiting for new server events…</p>
      </div>
      <p class="log-note">Only new events are shown. Logs are not stored by the admin panel and disappear when this page is reloaded.</p>
    </section>
    <p class="footer-note"><span>Admin panel on port 8080</span><span>Device sync on port 8281</span></p>
  </main>
</body>
</html>`

var errorPageHTML = pageHead + `<title>{{.Title}} · viveCServer</title>
</head>
<body class="centered-page">
  <main class="auth-shell compact">
    ` + authBrand + `
    <h1>{{.Title}}</h1>
    <p class="lede">{{.Message}}</p>
    <a class="button-link" href="/">Return home</a>
  </main>
</body>
</html>`

// The palette is vivenotes.net's own (website/static/style.css there): the same paper, panels, and
// azure, so the panel reads as part of the app it serves instead of as a generic admin template.
// The type is the system stack for the same reason the site uses it -- no font requests -- which
// this panel's CSP (no font-src) would refuse anyway.
const adminStylesheet = `
:root {
  color-scheme: dark;
  --paper: #0e1013;
  --paper-2: #14171c;
  --panel: #191d23;
  --panel-2: #1f242b;
  --line: #272d36;
  --line-soft: #1c2129;
  --line-strong: #38404c;
  --text: #e8ecf2;
  --text-2: #a8b2c0;
  --text-3: #6d7889;
  --azure: #2b8cff;
  --azure-hover: #3f99ff;
  --azure-text: #8fc3ff;
  --azure-soft: rgba(43, 140, 255, .13);
  --azure-glow: rgba(43, 140, 255, .28);
  --ink: #ff8c1a;
  --green: #35c759;
  --green-text: #6fe08d;
  --red: #ff5d68;
  --red-text: #ff9ba2;
  --grid: rgba(120, 150, 200, .055);
  --radius: 14px;
  --radius-lg: 20px;
  --sans: system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
  --mono: ui-monospace, "JetBrains Mono", "SF Mono", Menlo, Consolas, monospace;
  font-family: var(--sans);
}
*, *::before, *::after { box-sizing: border-box; }
/* Every device action redirects to #device-<id>; the sticky bar would otherwise cover that row. */
html { scroll-padding-top: 5.5rem; }
/* The page is a sheet of the app's grid paper, as vivenotes.net is. */
body {
  margin: 0; min-height: 100vh; color: var(--text); line-height: 1.5;
  background-color: var(--paper);
  background-image: linear-gradient(var(--grid) 1px, transparent 1px), linear-gradient(90deg, var(--grid) 1px, transparent 1px);
  background-size: 46px 46px;
  -webkit-font-smoothing: antialiased;
}
button, input { font: inherit; }
a { color: var(--azure); }
:focus-visible { outline: 2px solid var(--azure); outline-offset: 2px; }
/* A class that sets a display value outranks the browser's own [hidden] rule, and the panel actions
   carry one. Without this, hiding them on the notebooks tab would not hide them. */
[hidden] { display: none !important; }
h1 { margin: 0; font-size: clamp(1.9rem, 4.6vw, 2.6rem); font-weight: 760; line-height: 1.1; letter-spacing: -.032em; }
h2 { margin: 0; font-size: 1.1rem; font-weight: 700; letter-spacing: -.015em; }
h3 { margin: 0; font-size: 1rem; font-weight: 650; letter-spacing: -.01em; }
.lede { max-width: 52ch; margin: 1.15rem 0 0; color: var(--text-2); font-size: 1.02rem; text-wrap: pretty; }
.lede strong { color: var(--text); font-weight: 650; }
.visually-hidden { position: absolute; width: 1px; height: 1px; padding: 0; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

/* The ink line under a page title. */
.inked { position: relative; display: inline-block; }
.ink-stroke { position: absolute; left: -.03em; bottom: -.3em; width: calc(100% + .06em); height: .32em; overflow: visible; }
.ink-stroke path { fill: none; stroke: var(--ink); stroke-width: 3.5; stroke-linecap: round; opacity: .92; }
/* Written in once, on the signed-out pages only. The dashboard reloads after every device action,
   and a flourish replayed on each click is noise. */
@media (prefers-reduced-motion: no-preference) {
  .centered-page .ink-stroke { animation: ink-write .65s cubic-bezier(.35, .1, .25, 1) .2s both; }
}
@keyframes ink-write {
  from { clip-path: inset(-60% 102% -60% -2%); }
  to { clip-path: inset(-60% -2% -60% -2%); }
}

/* Controls */
button, .button-link {
  display: inline-flex; align-items: center; justify-content: center; min-height: 2.75rem; padding: .7rem 1.2rem;
  border: 1px solid transparent; border-radius: 11px; color: #fff; background: var(--azure);
  font-size: .95rem; font-weight: 650; letter-spacing: -.005em; text-decoration: none; cursor: pointer;
  transition: background-color .15s ease, border-color .15s ease, color .15s ease;
}
button:hover, .button-link:hover { background: var(--azure-hover); }
button:disabled { opacity: .5; cursor: not-allowed; }
.button-secondary { border-color: var(--line); color: var(--text); background: var(--panel-2); }
.button-secondary:hover { border-color: var(--line-strong); background: #262c35; }
.button-danger { border-color: rgba(255, 93, 104, .32); color: var(--red-text); background: transparent; }
.button-danger:hover { border-color: var(--red); color: #fff; background: rgba(255, 93, 104, .14); }
.button-small { min-height: 2.1rem; padding: .4rem .8rem; border-radius: 9px; font-size: .82rem; white-space: nowrap; }
.stacked-form { display: grid; gap: 1.1rem; }
.stacked-form button { margin-top: .35rem; box-shadow: 0 10px 30px -12px var(--azure-glow); }
label { display: grid; gap: .45rem; color: var(--text-2); font-size: .88rem; font-weight: 600; }
input {
  width: 100%; padding: .75rem .9rem; border: 1px solid var(--line); border-radius: 10px; outline: none;
  color: var(--text); background: var(--paper); transition: border-color .15s ease, box-shadow .15s ease;
}
input:hover { border-color: var(--line-strong); }
input:focus { border-color: var(--azure); box-shadow: 0 0 0 3px var(--azure-soft); }
.field-hint { color: var(--text-3); font-size: .78rem; font-weight: 450; }
.notice { margin: 0 0 1.25rem; padding: .75rem .9rem; border: 1px solid; border-radius: 10px; font-size: .88rem; line-height: 1.45; }
.notice.error { border-color: rgba(255, 93, 104, .32); color: var(--red-text); background: rgba(255, 93, 104, .08); }
.notice.success { border-color: rgba(53, 199, 89, .3); color: var(--green-text); background: rgba(53, 199, 89, .08); }

/* Signed-out pages */
.centered-page { display: grid; place-items: center; padding: 2.5rem 1rem; }
.auth-shell {
  width: min(100%, 27rem); padding: 2.1rem 2.25rem 2.25rem; border: 1px solid var(--line); border-radius: var(--radius-lg);
  background: var(--panel); box-shadow: 0 40px 80px -40px rgba(0, 0, 0, .9);
}
.auth-brand { display: flex; align-items: center; gap: .75rem; margin-bottom: 2.4rem; }
.auth-brand img { flex: none; border-radius: 10px; }
.auth-brand div { display: grid; line-height: 1.3; }
.auth-brand strong { font-size: 1rem; letter-spacing: -.012em; }
.auth-brand span { color: var(--text-3); font-size: .84rem; }
.auth-shell .lede { margin-bottom: 1.75rem; font-size: .96rem; }
.auth-shell.compact .lede { margin-bottom: 1.5rem; }
.security-note { margin: 1.5rem 0 0; color: var(--text-3); font-size: .8rem; }

/* Signed-in bar */
.topbar {
  position: sticky; top: 0; z-index: 10; display: flex; align-items: center; justify-content: space-between; gap: 1rem;
  padding: .7rem max(1rem, calc((100vw - 70rem) / 2)); border-bottom: 1px solid var(--line-soft);
  background: rgba(14, 16, 19, .82); backdrop-filter: blur(14px);
}
.topbar-identity { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem .7rem; min-width: 0; }
.brand { display: inline-flex; align-items: center; gap: .6rem; margin-right: .3rem; color: var(--text); text-decoration: none; }
.brand img { flex: none; border-radius: 8px; }
.brand-name { font-size: 1.02rem; font-weight: 700; letter-spacing: -.012em; }
.brand-product { padding-left: .6rem; border-left: 1px solid var(--line-strong); color: var(--text-2); font-size: .92rem; }
.version-tag { padding: .12rem .5rem; border: 1px solid var(--line); border-radius: 999px; color: var(--text-3); font-size: .74rem; font-weight: 600; font-variant-numeric: tabular-nums; white-space: nowrap; }

/* Overview */
.dashboard { width: min(100% - 2rem, 70rem); margin: 0 auto; padding: 3.5rem 0 2.5rem; }
.overview { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 2rem 3rem; margin-bottom: 2.75rem; }
.overview-title { flex: 1 1 24rem; min-width: 0; }
.ledger { display: flex; margin: 0; }
.ledger > div { padding: 0 1.5rem; border-left: 1px solid var(--line); }
.ledger > div:first-child { padding-left: 0; border-left: 0; }
.ledger > div:last-child { padding-right: 0; }
.ledger dt { color: var(--text-3); font-size: .82rem; }
.ledger dd { margin: .15rem 0 0; font-size: 1.45rem; font-weight: 700; letter-spacing: -.022em; font-variant-numeric: tabular-nums; white-space: nowrap; }
.ledger dd small { color: var(--text-3); font-size: .9rem; font-weight: 500; letter-spacing: 0; }

/* Panels */
.panel { overflow: hidden; border: 1px solid var(--line); border-radius: var(--radius-lg); background: var(--panel); }
.panel + .panel { margin-top: 1.25rem; }
.panel-heading { display: flex; align-items: center; justify-content: space-between; gap: 1rem; padding: 1rem 1.35rem; border-bottom: 1px solid var(--line); }
.panel-actions { display: flex; align-items: center; gap: .75rem; }
.count-badge {
  display: inline-grid; min-width: 1.6rem; height: 1.45rem; padding: 0 .4rem; place-items: center; border-radius: 999px;
  color: var(--text-3); background: rgba(255, 255, 255, .05); font-size: .74rem; font-weight: 650; font-variant-numeric: tabular-nums;
}
/* The tabs are a binder's section dividers: the chosen one joins the sheet below it, so which list
   is showing is a matter of shape and not only of colour. The tab strip is the panel's title, so the
   heading carries no h2 of its own. */
.panel-heading.tabbed { align-items: flex-end; padding: .7rem .9rem 0; background: var(--paper-2); }
.panel-heading.tabbed .panel-actions { align-self: center; padding-bottom: .7rem; }
.tab-strip { display: flex; gap: .2rem; }
.tab {
  position: relative; display: inline-flex; align-items: center; gap: .55rem; margin-bottom: -1px; padding: .65rem 1rem .75rem;
  border: 1px solid transparent; border-bottom: 0; border-radius: 12px 12px 0 0; color: var(--text-3);
  font-size: .98rem; font-weight: 650; letter-spacing: -.01em; text-decoration: none; transition: color .15s ease;
}
.tab:hover { color: var(--text); }
.tab.is-selected { border-color: var(--line); color: var(--text); background: var(--panel); }
.tab.is-selected::before { content: ""; position: absolute; top: -1px; right: 12px; left: 12px; height: 2px; border-radius: 0 0 2px 2px; background: var(--azure); }
.tab.is-selected .count-badge { color: var(--azure-text); background: var(--azure-soft); }

/* One row shape for both tabs. A notebook and a device are different things, but a list of them is
   the same list, and switching tabs should not feel like switching pages. */
/* minmax(0, 1fr), not the implicit auto track: an auto track grows to the rename field's intrinsic
   width, which on a phone pushed every device row past the panel's edge. */
.record-list { display: grid; grid-template-columns: minmax(0, 1fr); }
.record-row { display: flex; align-items: center; gap: 1rem; padding: 1rem 1.35rem; }
.record-row + .record-row { border-top: 1px solid var(--line-soft); }
/* The row a device action just redirected back to. */
.record-row:target { background: rgba(43, 140, 255, .06); }
.record-icon { display: grid; flex: 0 0 2.6rem; height: 2.6rem; place-items: center; border: 1px solid var(--line); border-radius: 10px; color: var(--azure); background: var(--panel-2); }
.record-icon.revoked { color: var(--text-3); }
/* The tile's own colour, drawn wide under the pen, so the pen cuts the tablet's outline where it
   crosses it instead of the two lines tangling. */
.record-icon .glyph-halo { stroke: var(--panel-2); stroke-width: 4; }
/* The notebook drawings are authored at 16px and drawn at 1.5rem, which is where the device glyph
   optically lands in the same tile. */
.record-icon img { display: block; width: 1.5rem; height: 1.5rem; }
.record-icon.archived img { filter: grayscale(1); opacity: .5; }
.record-main { flex: 1; min-width: 0; }
.record-title { display: flex; flex-wrap: wrap; align-items: center; gap: .3rem .6rem; }
.record-title strong { font-weight: 650; overflow-wrap: anywhere; }
.record-main p, .record-main small { display: block; margin: .2rem 0 0; color: var(--text-2); font-size: .86rem; }
.record-main small { margin-top: .1rem; color: var(--text-3); font-size: .8rem; }
.record-state { padding: .02rem .5rem; border: 1px solid var(--line); border-radius: 999px; color: var(--text-3); font-size: .72rem; font-weight: 600; }
.record-state.active { border-color: rgba(53, 199, 89, .3); color: var(--green-text); background: rgba(53, 199, 89, .08); }
.record-row button { min-height: 2.25rem; padding: .45rem .9rem; border-radius: 9px; font-size: .86rem; }
/* The rename field sizes to its own content rather than taking the shared full-width input rule, so
   a device row stays a row: the point of renaming is to tell two rows apart at a glance. */
.device-rename { display: flex; align-items: center; gap: .5rem; }
.device-rename input { width: 12rem; min-height: 2.25rem; padding: .45rem .7rem; font-size: .88rem; }
.archive-delete { display: grid; justify-items: end; gap: .35rem; }
/* The divider between the synced notebooks and the ones only this server still holds. It sits
   inside the list rather than above it, so the two groups read as one tab's contents split in two
   and not as two panels that happen to be adjacent. */
.list-divider { display: grid; gap: .15rem; padding: 1rem 1.35rem .8rem; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line-soft); background: rgba(14, 16, 19, .35); }
.list-divider:first-child { border-top: 0; }
.list-divider h3 { display: flex; align-items: center; gap: .5rem; font-size: .92rem; }
.list-divider p { max-width: 62ch; margin: 0; color: var(--text-3); font-size: .82rem; }
.list-note { margin: 0; padding: .75rem 1.35rem 1rem; border-top: 1px solid var(--line-soft); color: var(--text-3); font-size: .8rem; }
.empty-state { margin: 1.35rem; padding: 3rem 1.5rem; border: 1px dashed #3b4655; border-radius: var(--radius); text-align: center; }
.empty-state p { max-width: 44ch; margin: .35rem auto 0; color: var(--text-3); font-size: .9rem; }

/* Live logs */
.log-actions { display: flex; align-items: center; gap: .9rem; }
.log-status { display: inline-flex; align-items: center; gap: .45rem; color: var(--text-3); font-size: .82rem; font-weight: 600; }
.log-status span { width: 7px; height: 7px; border-radius: 50%; background: var(--ink); box-shadow: 0 0 0 3px rgba(255, 140, 26, .14); }
.log-status.live { color: var(--text-2); }
.log-status.live span { background: var(--green); box-shadow: 0 0 0 3px rgba(53, 199, 89, .16); }
.log-status.reconnecting { color: #ffb765; }
.log-output { min-height: 15rem; max-height: 28rem; overflow: auto; padding: .75rem 1.35rem; background: var(--paper); font-family: var(--mono); font-size: .78rem; line-height: 1.55; }
.log-empty { margin: 1.25rem 0; color: var(--text-3); font-family: var(--sans); font-size: .86rem; text-align: center; }
.log-row { display: grid; grid-template-columns: 11.5rem 3.5rem minmax(0, 1fr); gap: .75rem; padding: .3rem 0; border-bottom: 1px solid var(--line-soft); }
.log-time { color: var(--text-3); font-variant-numeric: tabular-nums; }
.log-level { color: var(--azure-text); font-weight: 700; }
.log-level.warn { color: #ffb765; }
.log-level.error { color: var(--red-text); }
.log-level.debug { color: var(--text-3); }
.log-message { min-width: 0; overflow-wrap: anywhere; color: var(--text); }
.log-attributes { grid-column: 3; overflow-wrap: anywhere; color: var(--text-3); }
.log-note { margin: 0; padding: .75rem 1.35rem; border-top: 1px solid var(--line); color: var(--text-3); font-size: .78rem; }
.footer-note { display: flex; flex-wrap: wrap; justify-content: center; gap: .25rem 1.5rem; margin: 1.5rem 0 0; color: var(--text-3); font-size: .8rem; }

@media (max-width: 720px) {
  .auth-shell { padding: 1.6rem 1.35rem 1.75rem; }
  .auth-brand { margin-bottom: 2rem; }
  .topbar { padding: .6rem 1rem; }
  .brand-product { display: none; }
  .dashboard { padding-top: 2.25rem; }
  .overview { gap: 1.75rem; margin-bottom: 2rem; }
  .ledger { width: 100%; }
  .ledger > div { flex: 1 1 auto; min-width: 0; padding: 0 .75rem; }
  .ledger dd { font-size: 1.05rem; white-space: normal; }
  /* Actions above the tabs, so the chosen tab still meets the list it opens. */
  .panel-heading.tabbed { flex-direction: column-reverse; align-items: stretch; gap: 0; padding: .6rem .6rem 0; }
  .panel-heading.tabbed .panel-actions { padding-bottom: .6rem; }
  .panel-actions form, .panel-actions button { width: 100%; }
  .tab { flex: 1; min-width: 0; justify-content: center; gap: .35rem; padding: .6rem .3rem .7rem; font-size: .86rem; }
  .tab .count-badge { min-width: 1.35rem; padding: 0 .3rem; }
  .record-row { flex-wrap: wrap; align-items: flex-start; }
  .record-row form { width: 100%; padding-left: 3.6rem; }
  .device-rename input { flex: 1; width: auto; min-width: 0; }
  .archive-delete button, .record-row form:not(.device-rename) button { width: 100%; }
  .live-log-panel .panel-heading { flex-wrap: wrap; }
  .log-row { grid-template-columns: 1fr 4rem; gap: .25rem .7rem; }
  .log-time { grid-column: 1; }
  .log-level { grid-column: 2; grid-row: 1; text-align: right; }
  .log-message, .log-attributes { grid-column: 1 / -1; }
}
@media (prefers-reduced-motion: reduce) {
  *, *::before, *::after { transition: none !important; animation: none !important; }
}
`

const adminScript = `
(() => {
  "use strict";

  // Tabs. The links work without this -- the server reads ?tab= and renders the same page with the
  // other panel showing -- so all this adds is doing it without a round trip, which also means the
  // page does not jump back to the top on every switch.
  const tabStrip = document.querySelector("[data-tab-strip]");
  if (tabStrip) {
    const tabs = Array.from(tabStrip.querySelectorAll("[data-tab]"));
    const panels = Array.from(document.querySelectorAll("[data-panel]"));

    function showTab(name) {
      for (const tab of tabs) {
        const selected = tab.dataset.tab === name;
        tab.classList.toggle("is-selected", selected);
        if (selected) {
          tab.setAttribute("aria-current", "page");
        } else {
          tab.removeAttribute("aria-current");
        }
      }
      for (const panel of panels) {
        panel.hidden = panel.dataset.panel !== name;
      }
    }

    for (const tab of tabs) {
      tab.addEventListener("click", (event) => {
        // Leave a modified click alone: it is somebody opening the tab in a new window.
        if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
          return;
        }
        event.preventDefault();
        showTab(tab.dataset.tab);
        // replaceState rather than pushState: switching tabs is not a place in history to go back
        // to, but a reload -- or the redirect after revoking a device -- should return here.
        history.replaceState(null, "", tab.href);
      });
    }
  }

  for (const form of document.querySelectorAll("form[data-confirm-message]")) {
    form.addEventListener("submit", (event) => {
      if (!window.confirm(form.dataset.confirmMessage)) {
        event.preventDefault();
      }
    });
  }

  const output = document.getElementById("live-log-output");
  const status = document.getElementById("live-log-status");
  const clearButton = document.getElementById("clear-live-logs");
  if (!output || !status || !clearButton || typeof EventSource === "undefined") {
    return;
  }

  const maximumRows = 400;

  function setStatus(state, label) {
    status.className = "log-status " + state;
    const indicator = document.createElement("span");
    indicator.setAttribute("aria-hidden", "true");
    status.replaceChildren(indicator, document.createTextNode(" " + label));
  }

  function showEmpty(message) {
    const empty = document.createElement("p");
    empty.className = "log-empty";
    empty.textContent = message;
    output.replaceChildren(empty);
  }

  function appendLog(event) {
    const distanceFromBottom = output.scrollHeight - output.scrollTop - output.clientHeight;
    const shouldFollow = distanceFromBottom < 60;
    const empty = output.querySelector(".log-empty");
    if (empty) {
      empty.remove();
    }

    const row = document.createElement("div");
    row.className = "log-row";

    const timestamp = document.createElement("time");
    timestamp.className = "log-time";
    const parsedTime = new Date(event.time);
    timestamp.textContent = Number.isNaN(parsedTime.getTime()) ? String(event.time || "") : parsedTime.toLocaleString();

    const level = document.createElement("span");
    const normalizedLevel = String(event.level || "info").toLowerCase();
    level.className = "log-level " + normalizedLevel;
    level.textContent = normalizedLevel;

    const message = document.createElement("span");
    message.className = "log-message";
    message.textContent = String(event.message || "");

    row.append(timestamp, level, message);

    const attributes = Object.entries(event.attributes || {})
      .sort(([left], [right]) => left.localeCompare(right))
      .map(([key, value]) => key + "=" + String(value))
      .join("  ");
    if (attributes) {
      const details = document.createElement("span");
      details.className = "log-attributes";
      details.textContent = attributes;
      row.append(details);
    }

    output.append(row);
    while (output.children.length > maximumRows) {
      output.firstElementChild.remove();
    }
    if (shouldFollow) {
      output.scrollTop = output.scrollHeight;
    }
  }

  const source = new EventSource("/admin/logs");
  source.addEventListener("ready", () => setStatus("live", "Live"));
  source.addEventListener("log", (message) => {
    try {
      appendLog(JSON.parse(message.data));
    } catch (_) {
      // Ignore a malformed event without interrupting later log delivery.
    }
  });
  source.onopen = () => setStatus("live", "Live");
  source.onerror = () => setStatus("reconnecting", "Reconnecting");

  clearButton.addEventListener("click", () => showEmpty("Waiting for new server events…"));
  window.addEventListener("pagehide", () => source.close(), { once: true });
})();
`
