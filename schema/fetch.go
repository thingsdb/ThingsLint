package schema

import (
	"fmt"
	"net"
	"strconv"
	"time"

	thingsdb "github.com/thingsdb/go-thingsdb"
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
	include_wpo_names: true,
	include_enums: true,
	include_funcs: true,
	include_procedures: true,
	include_modules: true,
});`

const liveSourcesQuery = `{
	funcs: try(funcs_info()) || nil,
	procedures: try(procedures_info()) || nil,
	types: try(types_info()) || nil,
	enums: try(enums_info()) || nil,
	tasks: try(tasks().map(|t| {
		id: t.id(),
		code: t.closure(),
		args: t.args().map(|a| type(a)),
	})) || nil,
};`

func Fetch(cfg ConnConfig) (*Interfaces, error) {
	conn, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return FetchConn(conn, cfg.Scope)
}

func FetchConn(conn *thingsdb.Conn, scope string) (*Interfaces, error) {
	var out Interfaces
	if err := conn.QueryInto(scope, interfacesQuery, nil, &out); err != nil {
		return nil, fmt.Errorf("query interfaces: %w", err)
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
	Funcs []struct {
		Name       string `msgpack:"name"`
		Definition string `msgpack:"definition"`
	} `msgpack:"funcs"`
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
	Tasks []struct {
		ID   int64    `msgpack:"id"`
		Code string   `msgpack:"code"`
		Args []string `msgpack:"args"`
	} `msgpack:"tasks"`
}

// FetchSources queries funcs_info(), procedures_info(), types_info(), and enums_info()
// and converts every func, procedure and method definition into a Source.
func FetchSources(cfg ConnConfig) ([]Source, error) {
	conn, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return FetchSourcesConn(conn, cfg.Scope)
}

func FetchSourcesConn(conn *thingsdb.Conn, scope string) ([]Source, error) {
	var resp liveSourcesResp
	if err := conn.QueryInto(scope, liveSourcesQuery, nil, &resp); err != nil {
		return nil, fmt.Errorf("query live sources: %w", err)
	}

	var sources []Source

	for _, p := range resp.Funcs {
		if p.Definition == "" {
			continue
		}
		sources = append(sources, Source{
			Name: "func:" + p.Name,
			Code: p.Definition,
		})
	}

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

	for _, t := range resp.Tasks {
		sources = append(sources, Source{
			Name: fmt.Sprintf("task:%d", t.ID),
			Code: t.Code,
			Args: t.Args,
		})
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
