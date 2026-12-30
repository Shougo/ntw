package compositor

import (
	"fmt"
	"regexp"
	"strings"
)

// A rule changes how a new window is placed, like sway's for_window and
// assign:
//
//	rule app_id=^zenity$ floating
//	rule app_id=^firefox$ workspace 2
//	rule app_id=^mpv$ fullscreen
//	rule title=^Picture-in-Picture$ floating
//	rule app_id=^foo$ tab              # never float, even as a dialog
//	rule app_id=^steam_app_ tearing on # see tearing.go
//
// Criteria are Go regular expressions, matched anywhere in the value as
// sway does (anchor them with ^ and $ to match the whole value). A rule
// with several criteria needs all of them to match. Rules apply when the
// window first commits and again when it maps, as the app_id and title
// may arrive in between; later changes of the title do not apply them
// again. Every matching rule applies, in order, so a later one wins.
// They are cleared by "reload", like key bindings.
type rule struct {
	appID, title *regexp.Regexp
	action       ruleAction
	workspace    int  // for ruleWorkspace, 1-based
	tearing      bool // for ruleTearing
	text         string
}

type ruleAction int

const (
	ruleFloating ruleAction = iota
	ruleTab
	ruleFullscreen
	ruleWorkspace
	ruleTearing
)

// parseRule parses the arguments of "rule".
func parseRule(args []string) (rule, error) {
	r := rule{text: strings.Join(args, " ")}
	i := 0
	for ; i < len(args); i++ {
		key, val, ok := strings.Cut(args[i], "=")
		if !ok {
			break
		}
		re, err := regexp.Compile(val)
		if err != nil {
			return r, fmt.Errorf("%s: %v", key, err)
		}
		switch key {
		case "app_id":
			r.appID = re
		case "title":
			r.title = re
		default:
			return r, fmt.Errorf("unknown criterion %q (want app_id or title)", key)
		}
	}
	if r.appID == nil && r.title == nil {
		return r, fmt.Errorf("want app_id=REGEXP or title=REGEXP")
	}
	rest := args[i:]
	switch strings.Join(rest, " ") {
	case "floating":
		r.action = ruleFloating
	case "tab":
		r.action = ruleTab
	case "fullscreen":
		r.action = ruleFullscreen
	default:
		if len(rest) == 2 && rest[0] == "workspace" {
			n, err := workspaceNumber(rest[1])
			if err != nil {
				return r, err
			}
			r.action = ruleWorkspace
			r.workspace = n
			return r, nil
		}
		if len(rest) == 2 && rest[0] == "tearing" {
			on, err := parseOnOff(rest[1])
			if err != nil {
				return r, fmt.Errorf("tearing: %v", err)
			}
			r.action = ruleTearing
			r.tearing = on
			return r, nil
		}
		return r, fmt.Errorf("want floating, tab, fullscreen, workspace N or tearing on|off after the criteria")
	}
	return r, nil
}

func (r rule) matches(appID, title string) bool {
	return (r.appID == nil || r.appID.MatchString(appID)) &&
		(r.title == nil || r.title.MatchString(title))
}

// placement is what the rules say about a window. floating is nil when no
// rule decides it, and so is tearing; workspace is 0 for the current one.
type placement struct {
	floating   *bool
	fullscreen bool
	workspace  int
	tearing    *bool
}

// placementFor applies every rule matching the window, in order.
func placementFor(rules []rule, appID, title string) placement {
	var p placement
	yes, no := true, false
	for _, r := range rules {
		if !r.matches(appID, title) {
			continue
		}
		switch r.action {
		case ruleFloating:
			p.floating = &yes
		case ruleTab:
			p.floating = &no
		case ruleFullscreen:
			p.fullscreen = true
		case ruleWorkspace:
			p.workspace = r.workspace
		case ruleTearing:
			p.tearing = &no
			if r.tearing {
				p.tearing = &yes
			}
		}
	}
	return p
}

// launched adds what the options of "spawn" say.
func (p *placement) launched(l launch) {
	if l.workspace != 0 {
		p.workspace = l.workspace
	}
	if l.floating {
		yes := true
		p.floating = &yes
	}
}

// cmdRules lists the rules, one per line, as they were given.
func cmdRules(s *Server, _ []string) (string, error) {
	var lines []string
	for _, r := range s.rules {
		lines = append(lines, r.text)
	}
	return strings.Join(lines, "\n"), nil
}

func cmdRule(s *Server, args []string) (string, error) {
	r, err := parseRule(args)
	if err != nil {
		return "", err
	}
	s.rules = append(s.rules, r)
	return "", nil
}
