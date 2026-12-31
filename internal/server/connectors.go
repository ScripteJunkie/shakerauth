package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"shakerauth/internal/store"
)

// connector is a kind of app that widgets can read. Most are only a list of where their values are.
type connector struct {
	Kind   string  `json:"kind"`
	Name   string  `json:"name"`
	Key    string  `json:"key"`  // what the app calls its key
	Hint   string  `json:"hint"` // where to get one
	Like   string  `json:"like,omitempty"`
	User   bool    `json:"user"` // also needs a username
	Open   bool    `json:"open"` // works without a key
	Fields []field `json:"-"`

	auth, header, format string
	login                func(context.Context, *http.Client, *store.Connection) ([2]string, error)
	read                 func(getter) ([]metric, error)
}

func connectorFor(kind string) *connector {
	if i := slices.IndexFunc(connectors, func(k *connector) bool { return k.Kind == kind }); i >= 0 {
		return connectors[i]
	}
	return nil
}

const settingsKey = "In the app, go to Settings > General > Security."

func arr(kind, name, version string, more ...field) *connector {
	return &connector{Kind: kind, Name: name, Key: "API key", Hint: settingsKey, auth: "header", header: "X-Api-Key", Fields: append(more,
		field{ID: "queue", Name: "In queue", Path: version + "/queue/status", Pick: "totalCount"},
		field{ID: "missing", Name: "Missing", Path: version + "/wanted/missing?pageSize=1", Pick: "totalRecords"},
		field{ID: "free", Name: "Free space", Path: version + "/diskspace", Pick: "0.freeSpace", Unit: "B"},
		field{ID: "issues", Name: "Health issues", Path: version + "/health", Pick: "#"},
	)}
}

var connectors = []*connector{
	{Kind: "adguard", Name: "AdGuard Home", Key: "Password", User: true, Hint: "The username and password you sign in to AdGuard Home with.", auth: "basic", read: readAdGuard},
	{Kind: "audiobookshelf", Name: "Audiobookshelf", Key: "API key", Hint: "In Audiobookshelf, go to Settings > API Keys.", auth: "bearer", Fields: []field{
		{ID: "libraries", Name: "Libraries", Path: "/api/libraries", Pick: "libraries.#"},
		{ID: "names", Name: "Library names", Path: "/api/libraries", Pick: "libraries", label: "name", text: "mediaType"},
	}},
	{Kind: "bazarr", Name: "Bazarr", Key: "API key", Hint: settingsKey, auth: "header", header: "X-API-KEY", Fields: []field{
		{ID: "episodes", Name: "Episodes missing subtitles", Path: "/api/episodes/wanted?length=1", Pick: "total"},
		{ID: "movies", Name: "Movies missing subtitles", Path: "/api/movies/wanted?length=1", Pick: "total"},
	}},
	{Kind: "frigate", Name: "Frigate", Key: "Token", Open: true, Hint: "Leave empty if you use Frigate's internal port.", auth: "bearer", Fields: []field{
		{ID: "cameras", Name: "Cameras", Path: "/api/stats", Pick: "cameras.#"},
		{ID: "detection", Name: "Detections per second", Path: "/api/stats", Pick: "detection_fps"},
		{ID: "uptime", Name: "Uptime", Path: "/api/stats", Pick: "service.uptime", Unit: "s"},
		{ID: "version", Name: "Version", Path: "/api/stats", Pick: "service.version"},
	}},
	{Kind: "glances", Name: "Glances", Key: "Password", User: true, Open: true, Hint: "Leave empty if Glances has no password. Needs version 4.", auth: "basic", Fields: []field{
		{ID: "cpu", Name: "CPU", Path: "/api/4/cpu", Pick: "total", Unit: "%"},
		{ID: "memory", Name: "Memory", Path: "/api/4/mem", Pick: "percent", Unit: "%"},
		{ID: "disk", Name: "Disk", Path: "/api/4/fs", Pick: "0.percent", Unit: "%"},
		{ID: "disks", Name: "Disks", Path: "/api/4/fs", label: "mnt_point", value: "percent", Unit: "%"},
		{ID: "swap", Name: "Swap", Path: "/api/4/memswap", Pick: "percent", Unit: "%"},
		{ID: "load", Name: "Load", Path: "/api/4/load", Pick: "min5"},
		{ID: "uptime", Name: "Uptime", Path: "/api/4/uptime"},
	}},
	{Kind: "gitea", Name: "Gitea or Forgejo", Key: "Access token", Hint: "In your account, go to Settings > Applications. It needs to read issues, notifications and repositories.", auth: "header", header: "Authorization", format: "token %s", Fields: []field{
		{ID: "notifications", Name: "Notifications", Path: "/api/v1/notifications/new", Pick: "new"},
		{ID: "issues", Name: "Open issues", Path: "/api/v1/repos/issues/search?type=issues&state=open&limit=1", Pick: total},
		{ID: "pulls", Name: "Pull requests", Path: "/api/v1/repos/issues/search?type=pulls&state=open&limit=1", Pick: total},
		{ID: "latest", Name: "Latest issues", Path: "/api/v1/repos/issues/search?type=issues&state=open&limit=50", label: "title", text: "repository.name"},
	}},
	{Kind: "grafana", Name: "Grafana", Key: "Service account token", Hint: "In Grafana, go to Administration > Service accounts.", auth: "bearer", Fields: []field{
		{ID: "alerts", Name: "Alerts firing", Path: "/api/alertmanager/grafana/api/v2/alerts", Pick: "#"},
		{ID: "firing", Name: "Firing", Path: "/api/alertmanager/grafana/api/v2/alerts", label: "labels.alertname", text: "labels.severity"},
		{ID: "dashboards", Name: "Dashboards", Path: "/api/search?type=dash-db", Pick: "#"},
	}},
	{Kind: "home-assistant", Name: "Home Assistant", Key: "Access token", Hint: "In Home Assistant, go to your profile > Security > Long-lived access tokens.", auth: "bearer", Fields: []field{
		{ID: "lights", Name: "Lights on", Path: "/api/states", Pick: "[entity_id^=light.].[state=on].#", of: "[entity_id^=light.].#"},
		{ID: "home", Name: "People home", Path: "/api/states", Pick: "[entity_id^=person.].[state=home].#", of: "[entity_id^=person.].#", private: true},
		{ID: "switches", Name: "Switches on", Path: "/api/states", Pick: "[entity_id^=switch.].[state=on].#", of: "[entity_id^=switch.].#"},
		{ID: "lit", Name: "Lights", Path: "/api/states", Pick: "[entity_id^=light.].[state=on]", label: "attributes.friendly_name"},
		{ID: "climate", Name: "Climate", Path: "/api/states", Pick: "[entity_id^=climate.]", label: "attributes.friendly_name", value: "attributes.current_temperature", Unit: "°"},
		{ID: "entities", Name: "Entities", Path: "/api/states", Pick: "#"},
	}},
	{Kind: "immich", Name: "Immich", Key: "API key", Hint: "In Immich, sign in as an admin and go to Account Settings > API Keys. It needs server.statistics and server.storage.", auth: "header", header: "X-Api-Key", Fields: []field{
		{ID: "photos", Name: "Photos", Path: "/api/server/statistics", Pick: "photos"},
		{ID: "videos", Name: "Videos", Path: "/api/server/statistics", Pick: "videos"},
		{ID: "used", Name: "Library size", Path: "/api/server/statistics", Pick: "usage", Unit: "B"},
		{ID: "disk", Name: "Disk", Path: "/api/server/storage", Pick: "diskUsagePercentage", Unit: "%"},
		{ID: "people", Name: "Photos by person", Path: "/api/server/statistics", Pick: "usageByUser", label: "userName", value: "photos", private: true},
	}},
	{Kind: "jellyfin", Name: "Jellyfin", Key: "API key", Hint: "In Jellyfin, go to Dashboard > API Keys.", auth: "header", header: "Authorization", format: `MediaBrowser Token="%s"`, read: readJellyfin},
	{Kind: "emby", Name: "Emby", Key: "API key", Hint: "In Emby, go to Settings > API Keys.", auth: "header", header: "X-Emby-Token", read: readJellyfin},
	{Kind: "karakeep", Name: "Karakeep", Key: "API key", Hint: "In Karakeep, go to Settings > API Keys.", auth: "bearer", Fields: []field{
		{ID: "bookmarks", Name: "Bookmarks", Path: "/api/v1/users/me/stats", Pick: "numBookmarks"},
		{ID: "favorites", Name: "Favorites", Path: "/api/v1/users/me/stats", Pick: "numFavorites"},
		{ID: "archived", Name: "Archived", Path: "/api/v1/users/me/stats", Pick: "numArchived"},
		{ID: "tags", Name: "Tags", Path: "/api/v1/users/me/stats", Pick: "numTags"},
	}},
	arr("lidarr", "Lidarr", "/api/v1", field{ID: "artists", Name: "Artists", Path: "/api/v1/artist", Pick: "#"}),
	{Kind: "mealie", Name: "Mealie", Key: "API token", Hint: "In Mealie, go to your profile > API Tokens.", auth: "bearer", Fields: []field{
		{ID: "recipes", Name: "Recipes", Path: "/api/households/statistics", Pick: "totalRecipes"},
		{ID: "categories", Name: "Categories", Path: "/api/households/statistics", Pick: "totalCategories"},
		{ID: "tags", Name: "Tags", Path: "/api/households/statistics", Pick: "totalTags"},
	}},
	{Kind: "miniflux", Name: "Miniflux", Key: "API key", Hint: "In Miniflux, go to Settings > API Keys.", auth: "header", header: "X-Auth-Token", Fields: []field{
		{ID: "unread", Name: "Unread", Path: "/v1/feeds/counters", Pick: "unreads.*"},
		{ID: "latest", Name: "Latest", Path: "/v1/entries?status=unread&order=published_at&direction=desc&limit=10", Pick: "entries", label: "title", text: "feed.title"},
	}},
	{Kind: "netdata", Name: "Netdata", Key: "Token", Open: true, Hint: "Leave empty if Netdata doesn't ask for one.", auth: "bearer", Fields: []field{
		{ID: "critical", Name: "Critical alarms", Path: "/api/v1/info", Pick: "alarms.critical"},
		{ID: "warning", Name: "Warnings", Path: "/api/v1/info", Pick: "alarms.warning"},
	}},
	{Kind: "nextcloud", Name: "Nextcloud", Key: "Monitoring token", Hint: "Set one with: occ config:app:set serverinfo token --value yourtoken", auth: "header", header: "NC-Token", Fields: []field{
		{ID: "active", Name: "Active today", Path: nextcloud, Pick: "ocs.data.activeUsers.last24hours"},
		{ID: "files", Name: "Files", Path: nextcloud, Pick: "ocs.data.nextcloud.storage.num_files"},
		{ID: "free", Name: "Free space", Path: nextcloud, Pick: "ocs.data.nextcloud.system.freespace", Unit: "B"},
		{ID: "shares", Name: "Shares", Path: nextcloud, Pick: "ocs.data.nextcloud.shares.num_shares"},
	}},
	{Kind: "paperless-ngx", Name: "Paperless-ngx", Key: "API token", Hint: "In Paperless, open your profile from the user menu.", auth: "header", header: "Authorization", format: "Token %s", Fields: []field{
		{ID: "documents", Name: "Documents", Path: "/api/statistics/", Pick: "documents_total"},
		{ID: "inbox", Name: "In inbox", Path: "/api/statistics/", Pick: "documents_inbox"},
	}},
	{Kind: "pi-hole", Name: "Pi-hole", Key: "Password", Hint: "Your Pi-hole password, or an app password. Needs version 6.", login: loginPihole, Fields: []field{
		{ID: "blocked", Name: "Blocked", Path: "/api/stats/summary", Pick: "queries.percent_blocked", Unit: "%"},
		{ID: "queries", Name: "Queries", Path: "/api/stats/summary", Pick: "queries.total"},
		{ID: "stopped", Name: "Queries blocked", Path: "/api/stats/summary", Pick: "queries.blocked"},
		{ID: "clients", Name: "Active clients", Path: "/api/stats/summary", Pick: "clients.active"},
		{ID: "domains", Name: "Domains on lists", Path: "/api/stats/summary", Pick: "gravity.domains_being_blocked"},
		{ID: "queries-over-time", Name: "Queries today", Path: "/api/history", Pick: "history.*.total"},
		{ID: "top", Name: "Top blocked", Path: "/api/stats/top_domains?blocked=true", Pick: "domains", label: "domain", value: "count", private: true},
	}},
	{Kind: "plex", Name: "Plex", Key: "Token", Hint: "The X-Plex-Token of the server's owner.", auth: "header", header: "X-Plex-Token", Fields: []field{
		{ID: "streams", Name: "Streams", Path: "/status/sessions", Pick: "MediaContainer.size"},
		{ID: "playing", Name: "Now playing", Path: "/status/sessions", Pick: "MediaContainer.Metadata", label: "title", text: "grandparentTitle", private: true},
		{ID: "libraries", Name: "Libraries", Path: "/library/sections", Pick: "MediaContainer.Directory", label: "title"},
	}},
	{Kind: "portainer", Name: "Portainer", Key: "Access token", Hint: "In Portainer, go to My account > Access tokens.", auth: "header", header: "X-API-Key", Fields: []field{
		{ID: "running", Name: "Containers running", Path: "/api/endpoints", Pick: "*.Snapshots.0.RunningContainerCount"},
		{ID: "stopped", Name: "Containers stopped", Path: "/api/endpoints", Pick: "*.Snapshots.0.StoppedContainerCount"},
		{ID: "unhealthy", Name: "Unhealthy", Path: "/api/endpoints", Pick: "*.Snapshots.0.UnhealthyContainerCount"},
		{ID: "stacks", Name: "Stacks", Path: "/api/endpoints", Pick: "*.Snapshots.0.StackCount"},
		{ID: "images", Name: "Images", Path: "/api/endpoints", Pick: "*.Snapshots.0.ImageCount"},
		{ID: "environments", Name: "Environments", Path: "/api/endpoints", label: "Name", value: "Snapshots.0.RunningContainerCount"},
	}},
	{Kind: "prowlarr", Name: "Prowlarr", Key: "API key", Hint: settingsKey, auth: "header", header: "X-Api-Key", Fields: []field{
		{ID: "indexers", Name: "Indexers", Path: "/api/v1/indexer", Pick: "#"},
		{ID: "queries", Name: "Queries", Path: "/api/v1/indexerstats", Pick: "indexers.*.numberOfQueries"},
		{ID: "grabs", Name: "Grabs", Path: "/api/v1/indexerstats", Pick: "indexers.*.numberOfGrabs"},
	}},
	{Kind: "proxmox", Name: "Proxmox VE", Key: "API token", Like: "user@pam!name=secret", Hint: "In Proxmox, go to Datacenter > Permissions > API Tokens. Give the token the PVEAuditor role on /.", auth: "header", header: "Authorization", format: "PVEAPIToken=%s", read: readProxmox},
	{Kind: "qbittorrent", Name: "qBittorrent", Key: "Password", User: true, Hint: "The username and password of its web interface.", login: loginQbittorrent, Fields: []field{
		{ID: "down", Name: "Download", Path: "/api/v2/transfer/info", Pick: "dl_info_speed", Unit: "B/s"},
		{ID: "up", Name: "Upload", Path: "/api/v2/transfer/info", Pick: "up_info_speed", Unit: "B/s"},
		{ID: "torrents", Name: "Torrents", Path: "/api/v2/torrents/info", Pick: "#"},
		{ID: "active", Name: "Downloading", Path: "/api/v2/torrents/info?filter=downloading", label: "name", value: "progress", times: 100, Unit: "%", private: true},
	}},
	arr("radarr", "Radarr", "/api/v3", field{ID: "movies", Name: "Movies", Path: "/api/v3/movie", Pick: "#"}, field{ID: "soon", Name: "Coming up", Path: "/api/v3/calendar", label: "title"}),
	{Kind: "romm", Name: "RomM", Key: "API token", Hint: "In RomM, go to Client API Tokens.", auth: "bearer", Fields: []field{
		{ID: "games", Name: "Games", Path: "/api/stats", Pick: "ROMS"},
		{ID: "platforms", Name: "Platforms", Path: "/api/stats", Pick: "PLATFORMS"},
		{ID: "size", Name: "Library size", Path: "/api/stats", Pick: "TOTAL_FILESIZE_BYTES", Unit: "B"},
	}},
	{Kind: "sabnzbd", Name: "SABnzbd", Key: "API key", Hint: "In SABnzbd, go to Config > General.", auth: "query", header: "apikey", Fields: []field{
		{ID: "speed", Name: "Speed", Path: "/api?mode=queue&output=json", Pick: "queue.kbpersec", times: 1024, Unit: "B/s"},
		{ID: "queue", Name: "In queue", Path: "/api?mode=queue&output=json", Pick: "queue.noofslots"},
		{ID: "left", Name: "Time left", Path: "/api?mode=queue&output=json", Pick: "queue.timeleft"},
		{ID: "active", Name: "Downloading", Path: "/api?mode=queue&output=json", Pick: "queue.slots", label: "filename", value: "percentage", Unit: "%", private: true},
	}},
	{Kind: "seerr", Name: "Seerr, Overseerr or Jellyseerr", Key: "API key", Hint: "In the app, go to Settings > General.", auth: "header", header: "X-Api-Key", Fields: []field{
		{ID: "pending", Name: "Pending requests", Path: "/api/v1/request/count", Pick: "pending"},
		{ID: "processing", Name: "Processing", Path: "/api/v1/request/count", Pick: "processing"},
		{ID: "available", Name: "Available", Path: "/api/v1/request/count", Pick: "available"},
		{ID: "total", Name: "Requests", Path: "/api/v1/request/count", Pick: "total"},
	}},
	arr("sonarr", "Sonarr", "/api/v3", field{ID: "series", Name: "Series", Path: "/api/v3/series", Pick: "#"}, field{ID: "soon", Name: "Coming up", Path: "/api/v3/calendar?includeSeries=true", label: "series.title", text: "title"}),
	{Kind: "speedtest", Name: "Speedtest Tracker", Key: "API token", Hint: "In Speedtest Tracker, go to API Tokens.", auth: "bearer", Fields: []field{
		{ID: "down", Name: "Download", Path: "/api/v1/results/latest", Pick: "data.download", times: 8, Unit: "b/s"},
		{ID: "up", Name: "Upload", Path: "/api/v1/results/latest", Pick: "data.upload", times: 8, Unit: "b/s"},
		{ID: "ping", Name: "Ping", Path: "/api/v1/results/latest", Pick: "data.ping", Unit: "ms"},
	}},
	{Kind: "tautulli", Name: "Tautulli", Key: "API key", Hint: "In Tautulli, go to Settings > Web Interface.", auth: "query", header: "apikey", Fields: []field{
		{ID: "streams", Name: "Streams", Path: "/api/v2?cmd=get_activity", Pick: "response.data.stream_count"},
		{ID: "transcodes", Name: "Transcoding", Path: "/api/v2?cmd=get_activity", Pick: "response.data.stream_count_transcode"},
		{ID: "bandwidth", Name: "Bandwidth", Path: "/api/v2?cmd=get_activity", Pick: "response.data.total_bandwidth", times: 1000, Unit: "b/s"},
		{ID: "playing", Name: "Now playing", Path: "/api/v2?cmd=get_activity", Pick: "response.data.sessions", label: "full_title", value: "progress_percent", Unit: "%", private: true},
	}},
	{Kind: "traefik", Name: "Traefik", Key: "Password", User: true, Open: true, Hint: "Leave empty if its dashboard has no password.", auth: "basic", Fields: []field{
		{ID: "routers", Name: "Routers", Path: "/api/overview", Pick: "http.routers.total"},
		{ID: "services", Name: "Services", Path: "/api/overview", Pick: "http.services.total"},
		{ID: "middlewares", Name: "Middlewares", Path: "/api/overview", Pick: "http.middlewares.total"},
		{ID: "errors", Name: "Router errors", Path: "/api/overview", Pick: "http.routers.errors"},
	}},
	{Kind: "custom", Name: "Any app with a JSON API", Key: "Key", Open: true},
}

// total is a count that an app gives in a header, next to one page of the list.
const total = "@total"

const nextcloud = "/ocs/v2.php/apps/serverinfo/api/v1/info?format=json"

func loginPihole(ctx context.Context, client *http.Client, c *store.Connection) (h [2]string, err error) {
	body, _ := json.Marshal(map[string]string{"password": c.Secret})
	r, err := http.NewRequestWithContext(ctx, "POST", c.Address+"/api/auth", bytes.NewReader(body))
	if err != nil {
		return h, bad("Enter a full address, such as https://app.example.com.")
	}
	r.Header.Set("Content-Type", "application/json")
	b, _, err := fetchApp(client, r)
	if err != nil {
		return h, err
	}
	var got struct{ Session struct{ SID string } }
	if json.Unmarshal(b, &got) != nil || got.Session.SID == "" {
		return h, errRefused
	}
	return [2]string{"X-FTL-SID", got.Session.SID}, nil
}

func loginQbittorrent(ctx context.Context, client *http.Client, c *store.Connection) (h [2]string, err error) {
	r, err := http.NewRequestWithContext(ctx, "POST", c.Address+"/api/v2/auth/login", strings.NewReader(url.Values{"username": {c.User}, "password": {c.Secret}}.Encode()))
	if err != nil {
		return h, bad("Enter a full address, such as https://app.example.com.")
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Referer", c.Address)
	res, err := client.Do(r)
	if err != nil {
		return h, bad("Couldn't reach the app at that address.")
	}
	res.Body.Close()
	var cookies []string
	for _, x := range res.Cookies() {
		cookies = append(cookies, x.Name+"="+x.Value)
	}
	if len(cookies) == 0 {
		return h, errRefused
	}
	return [2]string{"Cookie", strings.Join(cookies, "; ")}, nil
}

func share(used, of float64) float64 {
	if of <= 0 {
		return 0
	}
	return min(1, used/of)
}

func readProxmox(get getter) ([]metric, error) {
	type thing struct {
		Type, Status, Storage, Node, Name string
		CPU, MaxCPU, Uptime               float64
		Mem, MaxMem, Disk, MaxDisk        float64
		Shared, Template                  int
	}
	var got struct{ Data []thing }
	if err := get("/api2/json/cluster/resources", &got); err != nil {
		return nil, err
	}
	var cpu, cpus, mem, mems, disk, disks, uptime float64
	count := map[string][2]float64{}
	add := func(kind string, up bool) {
		n := count[kind]
		n[1]++
		if up {
			n[0]++
		}
		count[kind] = n
	}
	nodes, guests, stores := []item{}, []item{}, []item{}
	var names []string
	pct := func(n float64) *float64 { n *= 100; return &n }
	seen := map[string]bool{}
	slices.SortStableFunc(got.Data, func(a, b thing) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(a.Name, b.Name))
	})
	for _, x := range got.Data {
		up := x.Status == "online" || x.Status == "running"
		switch x.Type {
		case "node":
			add("node", up)
			nodes = append(nodes, item{Name: x.Node, Value: pct(x.CPU), Up: &up})
			if up {
				names = append(names, x.Node)
				cpu, cpus = cpu+x.CPU*x.MaxCPU, cpus+x.MaxCPU
				mem, mems = mem+x.Mem, mems+x.MaxMem
				uptime = max(uptime, x.Uptime)
			}
		case "qemu", "lxc":
			if x.Template == 1 {
				continue
			}
			add("guest", up)
			add(x.Type, up)
			it := item{Name: x.Name, Up: &up}
			if up {
				it.Value = pct(x.CPU)
			}
			guests = append(guests, it)
		case "storage":
			if x.Shared == 1 && seen[x.Storage] { // every node lists shared storage
				continue
			}
			seen[x.Storage] = true
			disk, disks = disk+x.Disk, disks+x.MaxDisk
			stores = append(stores, item{Name: x.Storage, Value: pct(share(x.Disk, x.MaxDisk))})
		}
	}
	if len(nodes) == 0 {
		return nil, bad("That token can't see any nodes. Give it the PVEAuditor role on /.")
	}
	of := func(id, name, kind string) metric {
		n := count[kind]
		return metric{ID: id, Name: name, Type: "number", Value: n[0], Of: n[1]}
	}
	out := []metric{number("cpu", "CPU", share(cpu, cpus)*100, "%"), number("memory", "Memory", share(mem, mems)*100, "%"), number("storage", "Storage", share(disk, disks)*100, "%"),
		of("guests", "Guests running", "guest"), of("vms", "Virtual machines", "qemu"), of("containers", "Containers", "lxc"), of("nodes", "Nodes online", "node"),
		{ID: "node-list", Name: "Nodes", Type: "list", Items: nodes, Unit: "%"}, {ID: "guest-list", Name: "Guests by CPU", Type: "list", Items: guests[:min(len(guests), most)], Unit: "%"},
		{ID: "storage-list", Name: "Storage pools", Type: "list", Items: stores[:min(len(stores), most)], Unit: "%"},
		number("memory-used", "Memory used", mem, "B"), number("storage-free", "Free storage", max(0, disks-disk), "B"), number("uptime", "Uptime", uptime, "s")}
	// The last hour of every node, added up. A widget without it is still a widget.
	type point struct{ CPU, MaxCPU, MemUsed, MemTotal, NetIn, NetOut float64 }
	hours := make([][]point, len(names))
	var wait sync.WaitGroup
	for i, n := range names[:min(len(names), 16)] {
		wait.Go(func() {
			var h struct{ Data []point }
			if get("/api2/json/nodes/"+url.PathEscape(n)+"/rrddata?timeframe=hour&cf=AVERAGE", &h) == nil {
				hours[i] = h.Data
			}
		})
	}
	wait.Wait()
	var c, m, down, up []float64
	for at := 0; ; at++ {
		var sum point
		any := false
		for _, h := range hours {
			if at < len(h) {
				p := h[at]
				any = true
				sum.CPU, sum.MaxCPU = sum.CPU+p.CPU*p.MaxCPU, sum.MaxCPU+p.MaxCPU
				sum.MemUsed, sum.MemTotal = sum.MemUsed+p.MemUsed, sum.MemTotal+p.MemTotal
				sum.NetIn, sum.NetOut = sum.NetIn+p.NetIn, sum.NetOut+p.NetOut
			}
		}
		if !any {
			break
		}
		if sum.MaxCPU == 0 {
			continue // the newest minute is often still empty
		}
		c, m = append(c, share(sum.CPU, sum.MaxCPU)*100), append(m, share(sum.MemUsed, sum.MemTotal)*100)
		down, up = append(down, sum.NetIn), append(up, sum.NetOut)
	}
	if len(c) > 1 {
		out = append(out, series("cpu-over-time", "CPU, last hour", c, "%"), series("memory-over-time", "Memory, last hour", m, "%"),
			series("net-in", "Network in", down, "B/s"), series("net-out", "Network out", up, "B/s"))
	}
	return out, nil
}

func series(id, name string, l []float64, unit string) metric {
	return metric{ID: id, Name: name, Type: "series", Points: l, Value: l[len(l)-1], Unit: unit}
}

// readJellyfin also reads Emby, which it came from.
func readJellyfin(get getter) ([]metric, error) {
	var counts struct{ MovieCount, SeriesCount, EpisodeCount, SongCount, BookCount float64 }
	if err := get("/Items/Counts", &counts); err != nil {
		return nil, err
	}
	var sessions []struct {
		NowPlayingItem *struct {
			Name, SeriesName string
			RunTimeTicks     float64
		}
		PlayState struct {
			PositionTicks float64
			IsPaused      bool
			PlayMethod    string
		}
	}
	if err := get("/Sessions", &sessions); err != nil {
		return nil, err
	}
	now, transcoding := []item{}, 0.0
	for _, x := range sessions {
		if i := x.NowPlayingItem; i != nil {
			at := share(x.PlayState.PositionTicks, i.RunTimeTicks) * 100
			going := !x.PlayState.IsPaused
			now = append(now, item{Name: i.Name, Text: i.SeriesName, Value: &at, Up: &going})
			if x.PlayState.PlayMethod == "Transcode" {
				transcoding++
			}
		}
	}
	out := []metric{number("streams", "Streams", float64(len(now)), ""), number("movies", "Movies", counts.MovieCount, ""), number("shows", "Shows", counts.SeriesCount, ""),
		number("episodes", "Episodes", counts.EpisodeCount, ""), number("transcoding", "Transcoding", transcoding, "")}
	for _, x := range []metric{number("songs", "Songs", counts.SongCount, ""), number("books", "Books", counts.BookCount, "")} {
		if x.Value > 0 {
			out = append(out, x)
		}
	}
	out = append(out, metric{ID: "playing", Name: "Now playing", Type: "list", Items: now, Unit: "%", private: true})
	var latest struct {
		Items []struct {
			Name           string
			ProductionYear int
		}
	}
	if get("/Items?SortBy=DateCreated&SortOrder=Descending&IncludeItemTypes=Movie,Series&Recursive=true&Limit=10", &latest) == nil && len(latest.Items) > 0 {
		l := []item{}
		for _, x := range latest.Items {
			it := item{Name: x.Name}
			if x.ProductionYear > 0 {
				it.Text = short(float64(x.ProductionYear))
			}
			l = append(l, it)
		}
		out = append(out, metric{ID: "latest", Name: "Recently added", Type: "list", Items: l})
	}
	return out, nil
}

func readAdGuard(get getter) ([]metric, error) {
	var got struct {
		Queries float64              `json:"num_dns_queries"`
		Blocked float64              `json:"num_blocked_filtering"`
		Took    float64              `json:"avg_processing_time"`
		Hours   []float64            `json:"dns_queries"`
		Stopped []float64            `json:"blocked_filtering"`
		Top     []map[string]float64 `json:"top_blocked_domains"`
		Asked   []map[string]float64 `json:"top_queried_domains"`
		Clients []map[string]float64 `json:"top_clients"`
	}
	if err := get("/control/stats", &got); err != nil {
		return nil, err
	}
	out := []metric{number("blocked", "Blocked", share(got.Blocked, got.Queries)*100, "%"), number("queries", "Queries", got.Queries, ""), number("stopped", "Queries blocked", got.Blocked, ""),
		number("speed", "Response time", got.Took*1000, "ms")}
	if len(got.Hours) > 1 {
		m := series("queries-over-time", "Queries over time", got.Hours, "")
		m.Value = got.Queries
		out = append(out, m)
	}
	if len(got.Stopped) > 1 {
		m := series("blocked-over-time", "Blocked over time", got.Stopped, "")
		m.Value = got.Blocked
		out = append(out, m)
	}
	for _, t := range []struct {
		id, name string
		l        []map[string]float64
	}{{"top-blocked", "Top blocked", got.Top}, {"top-queried", "Top domains", got.Asked}, {"top-clients", "Top clients", got.Clients}} {
		m := metric{ID: t.id, Name: t.name, Type: "list", Items: []item{}, private: true}
		for _, x := range t.l[:min(len(t.l), 10)] {
			for name, n := range x {
				m.Items = append(m.Items, item{Name: name, Value: &n})
			}
		}
		out = append(out, m)
	}
	return out, nil
}
