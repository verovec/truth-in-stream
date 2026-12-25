package config

import "fmt"

const (
	defaultClaudeBridgePort       = 8787
	defaultClaudeBridgeMaxPlanUse = 0.9
)

// ClaudeBridge configures cmd/claude-bridge, which runs the LLM stages and the web
// search on the operator's own Claude subscription. Token is the shared secret the
// backend sends as its Anthropic and Brave keys; it is never logged. MaxPlanUse is
// the share of a subscription window (0 to 1) after which the bridge stops asking.
type ClaudeBridge struct {
	Port       int
	Token      string
	MaxPlanUse float64
}

// LoadClaudeBridge reads the bridge settings. The token is required, so the bridge
// never runs open to every program on the machine.
func LoadClaudeBridge() (ClaudeBridge, error) {
	token, err := requireEnv("CLAUDE_BRIDGE_TOKEN")
	if err != nil {
		return ClaudeBridge{}, err
	}
	port, err := intEnv("CLAUDE_BRIDGE_PORT", defaultClaudeBridgePort, 1, 65535)
	if err != nil {
		return ClaudeBridge{}, err
	}
	maxPlanUse, err := floatEnv("CLAUDE_BRIDGE_MAX_PLAN_USE", defaultClaudeBridgeMaxPlanUse)
	if err != nil {
		return ClaudeBridge{}, err
	}
	// Written so that NaN is refused too.
	if !(maxPlanUse > 0 && maxPlanUse <= 1) {
		return ClaudeBridge{}, fmt.Errorf("config: CLAUDE_BRIDGE_MAX_PLAN_USE %v must be above 0 and at most 1", maxPlanUse)
	}
	return ClaudeBridge{
		Port:       port,
		Token:      token,
		MaxPlanUse: maxPlanUse,
	}, nil
}
