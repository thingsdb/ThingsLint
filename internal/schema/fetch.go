package schema

import (
	"fmt"
	"net"
	"strconv"
	"time"

	thingsdb "github.com/thingsdb/go-thingsdb"
	"github.com/vmihailenco/msgpack/v5"
)

type ConnConfig struct {
	Host     string
	Port     uint16
	Scope    string
	Token    string
	User     string
	Password string
	Timeout  time.Duration
}

const interfacesQuery = `interfaces({
	include_builtins: true,
	include_root: true,
	include_types: true,
	include_wpo_types: true,
	include_enums: true,
	include_procedures: true,
});`

const liveSourcesQuery = `{
	procedures: procedures_info(),
	types: types_info(),
	enums: enums_info(),
};`

func Fetch(cfg ConnConfig) (*Interfaces, error) {
	conn, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	var raw []byte
	res, err := conn.Query(cfg.Scope, interfacesQuery, nil)
	if err != nil {
		return nil, fmt.Errorf("query interfaces: %w", err)
	}

	// Re-encode to msgpack bytes (or decode directly if your go-thingsdb exposes raw bytes)
	raw, err = msgpack.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("marshal interfaces: %w", err)
	}

	var out Interfaces
	if err := msgpack.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode interfaces: %w", err)
	}
	return &out, nil
}

type methodInfo struct {
	Arguments       []string `msgpack:"arguments"`
	Definition      string   `msgpack:"definition"`
	Doc             string   `msgpack:"doc"`
	WithSideEffects bool     `msgpack:"with_side_effects"`
}

type liveSourcesResp struct {
	Procedures []struct {
		Name       string `msgpack:"name"`
		Definition string `msgpack:"definition"`
	} `msgpack:"procedures"`
	Types []struct {
		Name    string                `msgpack:"name"`
		Methods map[string]methodInfo `msgpack:"methods"`
	} `msgpack:"types"`
	Enums []struct {
		Name    string                `msgpack:"name"`
		Methods map[string]methodInfo `msgpack:"methods"`
	} `msgpack:"enums"`
}

// FetchSources queries procedures_info(), types_info(), and enums_info()
// and converts every procedure and method definition into a Source.
func FetchSources(cfg ConnConfig) ([]Source, error) {
	conn, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	res, err := conn.Query(cfg.Scope, liveSourcesQuery, nil)
	if err != nil {
		return nil, fmt.Errorf("query live sources: %w", err)
	}

	raw, err := msgpack.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("marshal live sources: %w", err)
	}

	var resp liveSourcesResp
	if err := msgpack.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decode live sources: %w", err)
	}

	var sources []Source

	for _, p := range resp.Procedures {
		if p.Definition == "" {
			continue
		}
		sources = append(sources, Source{
			Name: "procedure:" + p.Name,
			Code: p.Definition,
		})
	}

	for _, t := range resp.Types {
		for mname, m := range t.Methods {
			if m.Definition == "" {
				continue
			}
			sources = append(sources, Source{
				Name: fmt.Sprintf("type:%s.%s", t.Name, mname),
				Code: m.Definition,
			})
		}
	}

	for _, e := range resp.Enums {
		for mname, m := range e.Methods {
			if m.Definition == "" {
				continue
			}
			sources = append(sources, Source{
				Name: fmt.Sprintf("enum:%s.%s", e.Name, mname),
				Code: m.Definition,
			})
		}
	}

	return sources, nil
}

func connect(cfg ConnConfig) (*thingsdb.Conn, error) {
	host := cfg.Host
	port := cfg.Port
	if h, p, err := net.SplitHostPort(cfg.Host); err == nil {
		host = h
		if pn, err := strconv.ParseUint(p, 10, 16); err == nil {
			port = uint16(pn)
		}
	}
	if port == 0 {
		port = 9200
	}

	conn := thingsdb.NewConn(host, port, nil)
	if cfg.Timeout > 0 {
		conn.DefaultTimeout = cfg.Timeout
	}

	if err := conn.Connect(); err != nil {
		return nil, fmt.Errorf("connect %s:%d: %w", host, port, err)
	}

	if cfg.Token != "" {
		if err := conn.AuthToken(cfg.Token); err != nil {
			conn.Close()
			return nil, fmt.Errorf("auth token: %w", err)
		}
	} else {
		if err := conn.AuthPassword(cfg.User, cfg.Password); err != nil {
			conn.Close()
			return nil, fmt.Errorf("auth password: %w", err)
		}
	}

	return conn, nil
}
