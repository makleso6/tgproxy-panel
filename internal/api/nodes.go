package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"tgwebproxy/internal/crypto"
	"tgwebproxy/internal/domain"
	"tgwebproxy/internal/nodecheck"
	"tgwebproxy/internal/nodedriver"
	"tgwebproxy/internal/nodesvc"
	"tgwebproxy/internal/store/db"
	"tgwebproxy/internal/telemt"
	"tgwebproxy/internal/updates"
)

const installTokenTTL = 24 * time.Hour

type nodeJSON struct {
	ID            uuid.UUID `json:"id"`
	Name          string    `json:"name"`
	Hostname      string    `json:"hostname"`
	PublicIP      string    `json:"public_ip"`
	ACMEEmail     string    `json:"acme_email"`
	Status        string    `json:"status"`
	Online        bool      `json:"online"`
	Engine        string    `json:"engine"`
	TLSDomain     string    `json:"tls_domain"`
	TLSDomains    []string  `json:"tls_domains"`
	ClassicPort   int       `json:"classic_port"`
	BehindHAProxy bool      `json:"behind_haproxy"`
	AdTag         string    `json:"ad_tag"`
	TelemtVersion string    `json:"telemt_version"`
	TelemtBuild   string    `json:"telemt_build"`
	// TelemtUpdateAvailable is the pinned build this node is not running; empty means it is
	// on the build the panel pins.
	TelemtUpdateAvailable string `json:"telemt_update_available"`
	// TelemtCapabilities is the stored capability set; null means the panel has not worked
	// it out yet, and a null inside it is one capability it could not settle.
	TelemtCapabilities          json.RawMessage `json:"telemt_capabilities"`
	TelemtCapabilitiesCheckedAt *time.Time      `json:"telemt_capabilities_checked_at"`
	TProxyVersion               string          `json:"tproxy_version"`
	AgentVersion                string          `json:"agent_version"`
	MaxProfiles                 int             `json:"max_profiles"`
	ProfileCount                int             `json:"profile_count"`
	Dirty                       bool            `json:"dirty"`
	DirtySince                  *time.Time      `json:"dirty_since"`
	LastSeenAt                  *time.Time      `json:"last_seen_at"`
	LastApplyAt                 *time.Time      `json:"last_apply_at"`
	CreatedAt                   time.Time       `json:"created_at"`
	Health                      map[string]any  `json:"health,omitempty"`
	LastCheck                   json.RawMessage `json:"last_check"`
	// PeopleOnline and Connections come from the node's latest fresh snapshot, null without one
	// or while the node is offline.
	PeopleOnline *int32 `json:"people_online"`
	Connections  *int32 `json:"connections"`
	// WebCapacity is the chosen WEB session preset, null while the panel leaves telemt's own
	// limits alone. The values the node runs with are in health.web_capacity and
	// health.max_connections.
	WebCapacity          *int   `json:"web_capacity"`
	WebCapacitySupported bool   `json:"web_capacity_supported"`
	ClientMSS            string `json:"client_mss"`
	ClientMSSSupported   bool   `json:"client_mss_supported"`
}

func clientMSSSupported(n db.Node) bool {
	var caps nodedriver.TelemtCapabilities
	if n.Engine != db.NodeEngineTelemt || json.Unmarshal(n.TelemtCapabilities, &caps) != nil {
		return false
	}
	supported, _ := caps.Determined(telemt.CapClientMSS)
	return supported
}

func (s *Server) nodeJSON(r *http.Request, n db.Node) nodeJSON {
	count, _ := s.store.Q.CountNodeProfiles(r.Context(), n.ID)
	out := s.nodeJSONWithCount(r, n, count)
	if snap, err := s.store.Q.NodeLiveSnapshot(r.Context(), db.NodeLiveSnapshotParams{NodeID: n.ID, Since: liveSince()}); err == nil {
		out.setLive(snap.PeopleOnline, snap.SessionsLive)
	}
	return out
}

func (o *nodeJSON) setLive(people pgtype.Int4, connections int32) {
	o.PeopleOnline = int4Ptr(people)
	o.Connections = &connections
}

// nodeJSONWithCount is the single-node projection with the profile count already known.
func (s *Server) nodeJSONWithCount(r *http.Request, n db.Node, count int64) nodeJSON {
	out := nodeJSON{
		ID: n.ID, Name: n.Name, Hostname: n.Hostname, PublicIP: n.PublicIp, ACMEEmail: n.AcmeEmail, Status: string(n.Status),
		Online: s.driver != nil && s.driver.Online(n.ID), Engine: string(n.Engine), TLSDomain: n.TlsDomain, TLSDomains: n.TlsDomains,
		ClassicPort: int(n.ClassicPort), BehindHAProxy: n.BehindHaproxy, AdTag: n.AdTag, TelemtVersion: n.TelemtVersion,
		TelemtBuild: n.TelemtBuild, TelemtUpdateAvailable: n.TelemtUpdateAvailable,
		TelemtCapabilities:          json.RawMessage(n.TelemtCapabilities),
		TelemtCapabilitiesCheckedAt: n.TelemtCapabilitiesCheckedAt,
		TProxyVersion:               n.TproxyVersion, AgentVersion: n.AgentVersion,
		MaxProfiles: int(n.MaxProfiles), ProfileCount: int(count), Dirty: n.Dirty, DirtySince: n.DirtySince, LastSeenAt: n.LastSeenAt, LastApplyAt: n.LastApplyAt,
		CreatedAt:            n.CreatedAt,
		WebCapacitySupported: nodesvc.WebCapacitySupported(n),
		ClientMSS:            n.ClientMss,
		ClientMSSSupported:   clientMSSSupported(n),
	}
	if c := nodesvc.WebCapacityOf(n); c != 0 {
		out.WebCapacity = &c
	}
	if len(n.LastHealth) > 0 {
		var h nodedriver.HealthReport
		if err := json.Unmarshal(n.LastHealth, &h); err == nil {
			out.Health = healthJSON(h)
		}
	}
	if len(n.LastCheck) > 0 {
		out.LastCheck = redactLastCheck(n.LastCheck, principalCanWrite(r, "nodes"))
	}
	return out
}

func redactLastCheck(raw json.RawMessage, writer bool) json.RawMessage {
	if writer {
		return raw
	}
	var report nodecheck.Report
	if err := json.Unmarshal(raw, &report); err != nil {
		return nil
	}
	for i := range report.Results {
		report.Results[i].Detail = ""
	}
	redacted, err := json.Marshal(report)
	if err != nil {
		return nil
	}
	return redacted
}

func (s *Server) loadNode(w http.ResponseWriter, r *http.Request) (db.Node, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		notFound(w)
		return db.Node{}, false
	}
	n, err := s.store.Q.GetNode(r.Context(), id)
	if err != nil {
		notFound(w)
		return db.Node{}, false
	}
	return n, true
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.Q.ListNodesWithCounts(r.Context())
	if err != nil {
		internal(w)
		return
	}
	live, err := s.freshSnapshots(r.Context())
	if err != nil {
		internal(w)
		return
	}
	items := make([]nodeJSON, 0, len(rows))
	for _, row := range rows {
		item := s.nodeJSONWithCount(r, row.Node, row.ProfileCount)
		if snap, ok := live[row.Node.ID]; ok {
			item.setLive(snap.PeopleOnline, snap.SessionsLive)
		}
		items = append(items, item)
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": len(items)})
}

type createNodeReq struct {
	Name          string `json:"name"`
	Hostname      string `json:"hostname"`
	ACMEEmail     string `json:"acme_email"`
	PublicIP      string `json:"public_ip"`
	Engine        string `json:"engine"`
	TLSDomain     string `json:"tls_domain"`
	ClassicPort   int    `json:"classic_port"`
	BehindHAProxy bool   `json:"behind_haproxy"`
}

// defaultClassicPort is the Fake-TLS listener port telemt nodes get unless the operator picks another one.
const defaultClassicPort = 8443

func validateClassicPort(port int, engine string) string {
	if port == domain.SharedHTTPSPort && engine == string(domain.EngineTelemt) {
		return ""
	}
	if port < 1024 || port > 65535 {
		return "1024..65535, or 443 for a new telemt node"
	}
	return ""
}

var adTagRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// validateAdTag accepts an empty value or the 32 hex characters @MTProxybot issues.
func validateAdTag(tag string) string {
	if tag == "" || adTagRe.MatchString(tag) {
		return ""
	}
	return "32 lowercase hex characters, or empty to disable the sponsor channel"
}

// validatePublicIP accepts an empty value (the install script fills it in) or one IPv4 address.
func validatePublicIP(ip string) string {
	if ip == "" {
		return ""
	}
	if parsed := net.ParseIP(ip); parsed == nil || parsed.To4() == nil {
		return "IPv4 address"
	}
	return ""
}

func (s *Server) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req createNodeReq
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err.Error())
		return
	}
	req.Hostname = strings.ToLower(strings.TrimSpace(req.Hostname))
	req.TLSDomain = strings.ToLower(strings.TrimSpace(req.TLSDomain))
	req.PublicIP = strings.TrimSpace(req.PublicIP)
	if req.Engine == "" {
		req.Engine = string(domain.EngineTelemt)
	}
	if req.TLSDomain == "" {
		req.TLSDomain = req.Hostname
	}
	if req.ClassicPort == 0 {
		req.ClassicPort = defaultClassicPort
	}
	fields := map[string]string{}
	if strings.TrimSpace(req.Name) == "" {
		fields["name"] = "required"
	}
	if err := domain.ValidateHostname(req.Hostname); err != nil {
		fields["hostname"] = err.Error()
	}
	if _, err := mail.ParseAddress(req.ACMEEmail); err != nil {
		fields["acme_email"] = "valid email required for Let's Encrypt"
	}
	if !domain.Engine(req.Engine).Valid() {
		fields["engine"] = "tproxy or telemt"
	}
	if err := domain.ValidateHostname(req.TLSDomain); err != nil {
		fields["tls_domain"] = err.Error()
	}
	if msg := validateClassicPort(req.ClassicPort, req.Engine); msg != "" {
		fields["classic_port"] = msg
	}
	if req.ClassicPort == domain.SharedHTTPSPort && req.TLSDomain != req.Hostname {
		fields["tls_domain"] = "shared 443 requires the node hostname for the local HTTPS certificate"
	}
	if req.BehindHAProxy && (req.Engine != string(domain.EngineTelemt) || req.ClassicPort != domain.SharedHTTPSPort) {
		fields["behind_haproxy"] = "requires telemt on shared port 443"
	}
	if msg := validatePublicIP(req.PublicIP); msg != "" {
		fields["public_ip"] = msg
	}
	if len(fields) > 0 {
		validation(w, fields)
		return
	}
	if _, err := s.store.Q.GetNodeByHostname(r.Context(), req.Hostname); err == nil {
		conflict(w, "hostname already exists")
		return
	}
	token, err := crypto.NewToken(24)
	if err != nil {
		internal(w)
		return
	}
	hash := crypto.HashToken(token)
	exp := time.Now().Add(installTokenTTL)
	var node db.Node
	err = s.store.Tx(r.Context(), func(q *db.Queries) error {
		var err error
		node, err = q.CreateNode(r.Context(), db.CreateNodeParams{
			Name: req.Name, Hostname: req.Hostname, PublicIp: req.PublicIP, AcmeEmail: req.ACMEEmail,
			InstallTokenHash: &hash, InstallTokenExpires: &exp,
			Engine:        db.NullNodeEngine{NodeEngine: db.NodeEngine(req.Engine), Valid: true},
			TlsDomain:     &req.TLSDomain,
			ClassicPort:   pgtype.Int4{Int32: int32(req.ClassicPort), Valid: true},
			BehindHaproxy: req.BehindHAProxy,
		})
		if err != nil {
			return err
		}
		secret, err := crypto.NewSecretHex()
		if err != nil {
			return err
		}
		enc, err := s.box.EncryptString(secret)
		if err != nil {
			return err
		}
		_, err = q.CreateProfile(r.Context(), db.CreateProfileParams{NodeID: node.ID, Name: "default", SecretEnc: enc, Backend: "127.0.0.1:2398", CarrierMode: "https", Limits: []byte("{}")})
		return err
	})
	if err != nil {
		s.log.Error("create node", "err", err)
		internal(w)
		return
	}
	s.Audit(r.Context(), "node.create", "node", node.ID.String(), map[string]any{"hostname": node.Hostname, "engine": string(node.Engine)})
	writeJSON(w, 201, map[string]any{"node": s.nodeJSON(r, node), "install_command": s.installCommand(token), "expires_at": exp})
}

func (s *Server) installCommand(token string) string {
	return "curl -fsSL " + s.cfg.PublicURL + "/api/v1/install/" + token + ".sh | sudo bash"
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	writeJSON(w, 200, s.nodeJSON(r, n))
}

type patchNodeReq struct {
	Name        *string   `json:"name"`
	PublicIP    *string   `json:"public_ip"`
	MaxProfiles *int      `json:"max_profiles"`
	ACMEEmail   *string   `json:"acme_email"`
	TLSDomain   *string   `json:"tls_domain"`
	TLSDomains  *[]string `json:"tls_domains"`
	ClassicPort *int      `json:"classic_port"`
	AdTag       *string   `json:"ad_tag"`
	WebCapacity *int      `json:"web_capacity"`
	ClientMSS   *string   `json:"client_mss"`
}

func (s *Server) handlePatchNode(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	var req patchNodeReq
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err.Error())
		return
	}
	if req.Name != nil {
		n.Name = *req.Name
	}
	dirty := false
	if req.PublicIP != nil {
		ip := strings.TrimSpace(*req.PublicIP)
		if msg := validatePublicIP(ip); msg != "" {
			validation(w, map[string]string{"public_ip": msg})
			return
		}
		dirty = dirty || ip != n.PublicIp
		n.PublicIp = ip
	}
	if req.ACMEEmail != nil {
		if _, err := mail.ParseAddress(*req.ACMEEmail); err != nil {
			validation(w, map[string]string{"acme_email": "must be a valid email address"})
			return
		}
		n.AcmeEmail = *req.ACMEEmail
	}
	if req.MaxProfiles != nil {
		if *req.MaxProfiles < 1 || *req.MaxProfiles > domain.MaxNodeProfiles {
			validation(w, map[string]string{"max_profiles": "1.." + strconv.Itoa(domain.MaxNodeProfiles)})
			return
		}
		n.MaxProfiles = int32(*req.MaxProfiles)
	}
	capacityChanged := false
	if req.WebCapacity != nil {
		if !domain.ValidWebCapacity(*req.WebCapacity) {
			validation(w, map[string]string{"web_capacity": "one of 128, 256, 512, 1024, 2048"})
			return
		}
		if *req.WebCapacity != nodesvc.WebCapacityOf(n) {
			if msg := nodesvc.WebCapacityPresetUnsupported(n, *req.WebCapacity); msg != "" {
				validation(w, map[string]string{"web_capacity": msg})
				return
			}
			capacityChanged = true
		}
	}
	listeners := db.UpdateNodeParams{ID: n.ID, Name: n.Name, PublicIp: n.PublicIp, MaxProfiles: n.MaxProfiles, AcmeEmail: n.AcmeEmail}
	if req.ClientMSS != nil {
		mode := *req.ClientMSS
		switch {
		case n.Engine != db.NodeEngineTelemt:
			validation(w, map[string]string{"client_mss": "client MSS requires a Telemt node"})
			return
		case mode != "" && mode != "tspu" && mode != "off":
			validation(w, map[string]string{"client_mss": "expected an empty string, off or tspu"})
			return
		case mode != "" && mode != n.ClientMss && !clientMSSSupported(n):
			validation(w, map[string]string{"client_mss": "update the agent and wait for it to report ClientMSS support"})
			return
		}
		listeners.ClientMss = req.ClientMSS
		dirty = dirty || mode != n.ClientMss
	}
	if req.TLSDomain != nil {
		d := strings.ToLower(strings.TrimSpace(*req.TLSDomain))
		if err := domain.ValidateHostname(d); err != nil {
			validation(w, map[string]string{"tls_domain": err.Error()})
			return
		}
		listeners.TlsDomain = &d
		dirty = dirty || d != n.TlsDomain
	}
	if req.TLSDomains != nil {
		primary := n.TlsDomain
		if listeners.TlsDomain != nil {
			primary = *listeners.TlsDomain
		}
		extra, msg := normalizeExtraTLSDomains(primary, *req.TLSDomains)
		if msg == "" && len(extra) > 0 {
			msg = extraTLSDomainsUnsupported(n)
		}
		if msg != "" {
			validation(w, map[string]string{"tls_domains": msg})
			return
		}
		listeners.TlsDomains = extra
		dirty = dirty || !slices.Equal(extra, n.TlsDomains)
	} else if listeners.TlsDomain != nil && slices.Contains(n.TlsDomains, *listeners.TlsDomain) {
		listeners.TlsDomains = slices.DeleteFunc(slices.Clone(n.TlsDomains), func(d string) bool { return d == *listeners.TlsDomain })
	}
	if req.ClassicPort != nil {
		if msg := validateClassicPort(*req.ClassicPort, string(n.Engine)); msg != "" {
			validation(w, map[string]string{"classic_port": msg})
			return
		}
		// Only the installer can move Caddy and change its PROXY protocol wrapper.
		if (*req.ClassicPort == domain.SharedHTTPSPort) != (n.ClassicPort == domain.SharedHTTPSPort) {
			validation(w, map[string]string{"classic_port": "changing shared 443 mode requires a new node installation"})
			return
		}
		listeners.ClassicPort = pgtype.Int4{Int32: int32(*req.ClassicPort), Valid: true}
		dirty = dirty || int32(*req.ClassicPort) != n.ClassicPort
	}
	if n.ClassicPort == domain.SharedHTTPSPort {
		if listeners.TlsDomain != nil && *listeners.TlsDomain != n.Hostname {
			validation(w, map[string]string{"tls_domain": "shared 443 requires the node hostname"})
			return
		}
		if len(listeners.TlsDomains) > 0 {
			validation(w, map[string]string{"tls_domains": "shared 443 serves only the node hostname"})
			return
		}
	}
	if req.AdTag != nil {
		tag := strings.ToLower(strings.TrimSpace(*req.AdTag))
		if msg := validateAdTag(tag); msg != "" {
			validation(w, map[string]string{"ad_tag": msg})
			return
		}
		listeners.AdTag = &tag
		dirty = dirty || tag != n.AdTag
	}
	updated, err := s.store.Q.UpdateNode(r.Context(), listeners)
	if err != nil {
		internal(w)
		return
	}
	if capacityChanged {
		updated, err = s.store.Q.SetNodeWebCapacity(r.Context(), db.SetNodeWebCapacityParams{
			ID: n.ID, TelemtWebCapacity: pgtype.Int4{Int32: int32(*req.WebCapacity), Valid: true},
		})
		if err != nil {
			internal(w)
			return
		}
		dirty = true
	}
	if dirty {
		if err := s.store.Q.SetNodeDirty(r.Context(), db.SetNodeDirtyParams{ID: n.ID, Dirty: true}); err != nil {
			s.log.Error("mark node dirty", "err", err)
		}
		updated, err = s.store.Q.GetNode(r.Context(), n.ID)
		if err != nil {
			internal(w)
			return
		}
	}
	meta := map[string]any{}
	if req.ClientMSS != nil && *req.ClientMSS != n.ClientMss {
		meta["client_mss"] = *req.ClientMSS
	}
	if capacityChanged {
		meta["web_capacity"] = *req.WebCapacity
	}
	s.Audit(r.Context(), "node.update", "node", n.ID.String(), meta)
	writeJSON(w, 200, s.nodeJSON(r, updated))
}

// maxExtraTLSDomains bounds the extra Fake-TLS domains of one node; each adds a link per key and a TLS profile telemt fetches at startup.
const maxExtraTLSDomains = 8

// minAgentForExtraTLSDomains is the first agent release that writes censorship.tls_domains.
const minAgentForExtraTLSDomains = "2.9.2"

// normalizeExtraTLSDomains lower-cases and validates the extra domains, dropping the primary and repeats.
func normalizeExtraTLSDomains(primary string, domains []string) ([]string, string) {
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || d == primary || slices.Contains(out, d) {
			continue
		}
		if err := domain.ValidateHostname(d); err != nil {
			return nil, d + ": " + err.Error()
		}
		out = append(out, d)
	}
	if len(out) > maxExtraTLSDomains {
		return nil, "at most " + strconv.Itoa(maxExtraTLSDomains) + " extra domains"
	}
	return out, ""
}

// extraTLSDomainsUnsupported explains why a node cannot take extra domains, or returns "".
func extraTLSDomainsUnsupported(n db.Node) string {
	if n.Engine != db.NodeEngineTelemt {
		return "extra Fake-TLS domains need a telemt node"
	}
	if n.AgentVersion != "" && updates.Newer(minAgentForExtraTLSDomains, n.AgentVersion) {
		return "agent " + n.AgentVersion + " cannot apply extra domains; run tgwp-agent upgrade on the node first (needs " + minAgentForExtraTLSDomains + ")"
	}
	return ""
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	if err := s.store.Q.DeleteNode(r.Context(), n.ID); err != nil {
		internal(w)
		return
	}
	s.Audit(r.Context(), "node.delete", "node", n.ID.String(), map[string]any{"hostname": n.Hostname})
	w.WriteHeader(204)
}

func (s *Server) handleNodeRegistrationSecret(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	p, err := s.store.Q.GetNodeProfileByName(r.Context(), db.GetNodeProfileByNameParams{NodeID: n.ID, Name: "default"})
	if err != nil {
		s.log.Error("node registration secret: load default profile", "err", err, "node", n.ID)
		internal(w)
		return
	}
	secret, err := s.box.DecryptString(p.SecretEnc)
	if err != nil {
		s.log.Error("node registration secret: decrypt", "err", err, "node", n.ID)
		internal(w)
		return
	}
	// @MTProxybot takes the bare 32-hex secret and refuses anything else, including the ee form
	// a Fake-TLS client uses - registration is only how the ad tag is issued, and the share link
	// the bot prints afterwards is not the link to hand out. The address is the hostname, because
	// that is what clients dial and what the panel's own links carry; the public IP is not always
	// even the address the node listens on, behind a provider's NAT it is not.
	writeJSON(w, 200, map[string]any{
		"secret":  secret,
		"address": net.JoinHostPort(n.Hostname, strconv.Itoa(int(n.ClassicPort))),
	})
}

func (s *Server) handleInstallCommand(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	token, err := crypto.NewToken(24)
	if err != nil {
		internal(w)
		return
	}
	hash := crypto.HashToken(token)
	exp := time.Now().Add(installTokenTTL)
	if err := s.store.Q.SetNodeInstallToken(r.Context(), db.SetNodeInstallTokenParams{ID: n.ID, InstallTokenHash: &hash, InstallTokenExpires: &exp}); err != nil {
		internal(w)
		return
	}
	s.Audit(r.Context(), "node.install_token", "node", n.ID.String(), nil)
	writeJSON(w, 200, map[string]any{"command": s.installCommand(token), "expires_at": exp})
}

func (s *Server) driverErr(w http.ResponseWriter, err error) {
	if errors.Is(err, nodedriver.ErrOffline) {
		writeError(w, 503, "node_offline", "node is offline", nil)
		return
	}
	writeError(w, 502, "node_error", err.Error(), nil)
}

func (s *Server) handleNodeHealth(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	h, err := s.driver.Health(r.Context(), n.ID)
	if err != nil {
		s.driverErr(w, err)
		return
	}
	writeJSON(w, 200, healthJSON(h))
}

func healthJSON(h nodedriver.HealthReport) map[string]any {
	// dcs is always a list, never null: the SPA iterates it for every engine.
	dcs := make([]map[string]any, 0, len(h.DCs))
	for _, d := range h.DCs {
		dcs = append(dcs, map[string]any{"dc": d.DC, "latency_ms": d.LatencyMs, "known": d.Known, "ip_preference": d.IPPreference})
	}
	out := map[string]any{
		"relay_active": h.RelayActive, "mtproxy_active": h.MTProxyActive, "caddy_active": h.CaddyActive,
		"healthz": h.Healthz, "readyz": h.Readyz, "tproxy_version": h.TProxyVersion, "agent_version": h.AgentVersion,
		"uptime_seconds": h.UptimeSeconds, "cpu_percent": h.CPUPercent, "mem_used_percent": h.MemUsedPercent,
		"disk_used_percent": h.DiskUsedPercent, "profile_count": h.ProfileCount,
		"dcs": dcs, "upstream_healthy": h.UpstreamHealthy, "upstream_fails": h.UpstreamFails,
		"effective_latency_ms": h.EffectiveLatencyMs, "connect_success_total": h.ConnectSuccessTotal,
		"connect_fail_total": h.ConnectFailTotal, "upstream_last_check_age_secs": h.UpstreamLastCheckAgeSecs,
		"dc_data_available": h.DcDataAvailable,
		"reliability":       h.Reliability,
		"web_runtime":       webRuntimeJSON(h.Web),
	}
	// Absent from agents that do not measure them, and left out rather than sent as zero.
	for key, v := range map[string]*float64{
		"cpu_utilisation_percent": h.CPUUtilisationPercent,
		"load_average_1":          h.LoadAverage1,
		"load_average_5":          h.LoadAverage5,
		"load_average_15":         h.LoadAverage15,
	} {
		if v != nil {
			out[key] = *v
		}
	}
	if h.WebCapacity > 0 {
		out["web_capacity"] = h.WebCapacity
	}
	if h.MaxConnections > 0 {
		out["max_connections"] = h.MaxConnections
	}
	return out
}

func (s *Server) handleNodeProfiles(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("live") == "1" {
		ps, err := s.driver.GetProfiles(r.Context(), n.ID)
		if err != nil {
			s.driverErr(w, err)
			return
		}
		items := make([]map[string]any, 0, len(ps))
		for _, p := range ps {
			items = append(items, map[string]any{"name": p.Name, "backend": p.Backend, "carrier_mode": p.CarrierMode, "limits": p.Limits})
		}
		writeJSON(w, 200, map[string]any{"items": items, "total": len(items)})
		return
	}
	rows, err := s.store.Q.ListNodeProfilesWithKey(r.Context(), n.ID)
	if err != nil {
		internal(w)
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, p := range rows {
		item := map[string]any{
			"id": p.ID, "name": p.Name, "access_key_id": p.AccessKeyID, "backend": p.Backend,
			"carrier_mode": p.CarrierMode, "limits": json.RawMessage(p.Limits), "sync_state": p.SyncState, "created_at": p.CreatedAt,
			"key_label": "", "key_expires_at": p.KeyExpiresAt, "telemt_limits": telemtLimitsJSON(p.KeyTelemtLimits),
		}
		if p.KeyLabel != nil {
			item["key_label"] = *p.KeyLabel
		}
		items = append(items, item)
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleNodeStats(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	st, err := s.driver.Stats(r.Context(), n.ID)
	if err != nil {
		s.driverErr(w, err)
		return
	}
	counters, _ := nodedriver.SplitIPLists(st)
	writeJSON(w, 200, counters)
}

func (s *Server) handleNodeMetrics(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	text, err := s.driver.Metrics(r.Context(), n.ID)
	if err != nil {
		s.driverErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = w.Write([]byte(text))
}

func (s *Server) handleNodeRestart(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	if err := s.driver.RestartRelay(r.Context(), n.ID); err != nil {
		s.driverErr(w, err)
		return
	}
	s.Audit(r.Context(), "node.restart_relay", "node", n.ID.String(), nil)
	w.WriteHeader(204)
}

func (s *Server) handleNodeApply(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	_ = s.store.Q.SetNodeDirty(r.Context(), db.SetNodeDirtyParams{ID: n.ID, Dirty: true})
	if s.applyNow != nil {
		s.applyNow(context.WithoutCancel(r.Context()), n.ID)
	}
	s.Audit(r.Context(), "node.apply", "node", n.ID.String(), nil)
	writeJSON(w, 202, map[string]any{"queued": true})
}

func (s *Server) handleNodeJobs(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 20
	}
	rows, err := s.store.Q.ListNodeApplyJobs(r.Context(), db.ListNodeApplyJobsParams{NodeID: n.ID, Limit: int32(limit)})
	if err != nil {
		internal(w)
		return
	}
	writeJSON(w, 200, map[string]any{"items": rows})
}

func (s *Server) handleNodeLogs(w http.ResponseWriter, r *http.Request) {
	n, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// Malformed query strings must not silently drop format=summary and
	// downgrade the request to a raw stream.
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["format"]) > 1 {
		badRequest(w, "invalid log query")
		return
	}
	service := query.Get("services")
	if service == "" {
		service = "tproxy-server"
		if n.Engine == db.NodeEngineTelemt {
			service = "telemt"
		}
	}
	lines, _ := strconv.Atoi(query.Get("lines"))
	switch query.Get("format") {
	case "summary":
		s.nodeLogSummary(w, r.Context(), n, query, service, lines)
		return
	case "", "sse":
	default:
		validation(w, map[string]string{"format": "must be summary or sse"})
		return
	}
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	follow := query.Get("follow") == "1"
	ch, err := s.driver.TailLogs(r.Context(), n.ID, strings.Split(service, ","), lines, follow)
	if err != nil {
		s.driverErr(w, err)
		return
	}
	sse := newSSE(w)
	for line := range ch {
		if err := sse.send("log", map[string]any{"service": line.Service, "line": line.Line, "time": line.Time}); err != nil {
			return
		}
	}
	_ = sse.send("end", map[string]any{})
}

func (s *Server) nodeLogSummary(w http.ResponseWriter, ctx context.Context, n db.Node, query url.Values, service string, lines int) {
	if len(query["services"]) > 1 || !domain.Engine(n.Engine).LogService(service) {
		validation(w, map[string]string{"services": "choose one service for this engine"})
		return
	}
	if !query.Has("lines") {
		lines = 200
	}
	if lines < 1 || lines > domain.MaxLogSummaryLines || len(query["lines"]) > 1 {
		validation(w, map[string]string{"lines": "must be between 1 and 500"})
		return
	}
	if query.Has("follow") && (query.Get("follow") != "0" || len(query["follow"]) > 1) {
		validation(w, map[string]string{"follow": "summaries are snapshots"})
		return
	}
	items, err := s.driver.LogSummary(ctx, n.ID, service, lines)
	switch {
	case errors.Is(err, nodedriver.ErrOffline):
		s.driverErr(w, err)
	case errors.Is(err, nodedriver.ErrLogSummaryUnavailable):
		writeError(w, 503, "log_summary_unavailable", "log summaries are unavailable for this service or agent", nil)
	case err != nil:
		writeError(w, 502, "node_error", "could not read service events", nil)
	default:
		writeJSON(w, 200, map[string]any{"items": items, "total": len(items)})
	}
}
