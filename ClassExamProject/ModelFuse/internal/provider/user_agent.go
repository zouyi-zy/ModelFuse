package provider

// PassesUserAgent says a request to p goes with the User-Agent of the agent
// that sent it (#1851): p is a key+URL provider, and the user didn't set
// it to go as modelfuse (ModelFuseUserAgent). A signed-in account and a
// plugin's provider sign as their own client; OpenCode's, Cline's and
// Kilo's gateways are sent the client they serve (OwnClient), and another
// modelfuse is told modelfuse by it: none of them takes the agent's in its place.
func (p Provider) PassesUserAgent() bool {
	return !p.ModelFuseUserAgent && p.Account == nil && !p.OwnClient()
}

// OwnClient says modelfuse's requests to p go as a client the vendor serves,
// whatever agent sent them: OpenCode's gateway is sent OpenCode's
// User-Agent, Cline's Cline's, Kilo's the Kilo CLI's, and another modelfuse
// modelfuse's.
func (p Provider) OwnClient() bool {
	return p.IsOpenCode() || p.IsCline() || p.IsKilo() || p.IsRemoteModelFuse()
}
