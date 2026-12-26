package compose

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/froeschke/serve/internal/plan"
)

func FromPlan(p *plan.RuntimePlan) (*File, error) {
	f := &File{
		Name:     p.ProjectID,
		Services: map[string]*Service{},
		Networks: map[string]*Network{
			"default":     {Name: p.ProjectID + "_default"},
			"serve-proxy": {Name: "serve-proxy", External: true},
		},
		Volumes: map[string]*Volume{},
	}
	for _, sp := range p.Services {
		svc := &Service{
			Image:           sp.Image,
			Command:         sp.Command,
			Entrypoint:      sp.Entrypoint,
			Environment:     sp.Environment,
			Ports:           sp.Ports,
			User:            sp.User,
			WorkingDir:      sp.WorkingDir,
			Restart:         sp.Restart,
			StopGracePeriod: sp.StopGrace,
			Tty:             sp.Tty,
			StdinOpen:       sp.StdinOpen,
			ExtraHosts:      sp.ExtraHosts,
			Labels:          sp.Labels,
			Profiles:        sp.Profiles,
		}
		if sp.Build {
			svc.Build = &Build{Context: sp.BuildContext}
			if sp.Dockerfile != "" {
				if abs, err := filepath.Abs(sp.Dockerfile); err == nil {
					svc.Build.Dockerfile = abs
				} else {
					svc.Build.Dockerfile = sp.Dockerfile
				}
			}
		}
		if len(sp.DependsOn) > 0 {
			svc.DependsOn = map[string]*DependsOn{}
			for _, dep := range sp.DependsOn {
				condition := "service_started"
				if target := p.Service(dep); target != nil && target.Healthcheck != nil && !target.Healthcheck.Disable {
					condition = "service_healthy"
				}
				svc.DependsOn[dep] = &DependsOn{Condition: condition}
			}
		}
		for _, v := range sp.Volumes {
			switch {
			case v.Source != "":
				entry := v.Source + ":" + v.Target
				if v.ReadOnly {
					entry += ":ro"
				}
				svc.Volumes = append(svc.Volumes, entry)
			case v.Key != "":
				entry := v.Key + ":" + v.Target
				svc.Volumes = append(svc.Volumes, entry)
				f.Volumes[v.Key] = &Volume{Name: v.Name}
			default:
				return nil, fmt.Errorf("service %s volume %s has neither a bind source nor a volume key", sp.ID, v.Target)
			}
		}
		if sp.Healthcheck != nil {
			svc.Healthcheck = &Healthcheck{
				Test:        sp.Healthcheck.Test,
				Interval:    sp.Healthcheck.Interval,
				Timeout:     sp.Healthcheck.Timeout,
				Retries:     sp.Healthcheck.Retries,
				StartPeriod: sp.Healthcheck.StartPeriod,
				Disable:     sp.Healthcheck.Disable,
			}
		}
		if len(sp.Networks) > 0 {
			svc.Networks = map[string]*NetworkAttach{}
			for _, n := range sp.Networks {
				// Compose publishes the generic service name as an alias on every
				// network it manages, which collides on the shared proxy network.
				if n == plan.ProxyNetwork {
					continue
				}
				svc.Networks[n] = &NetworkAttach{}
			}
			if len(svc.Networks) == 0 {
				svc.Networks = nil
			}
		}
		f.Services[sp.ID] = svc
	}
	return f, nil
}

func RenderProject(p *plan.RuntimePlan) ([]byte, error) {
	f, err := FromPlan(p)
	if err != nil {
		return nil, err
	}
	header := fmt.Sprintf("project: %s\nroot: %s\ndomain: %s", p.ProjectID, p.Root, p.Domain)
	return Render(f, header)
}

func HeaderComment(p *plan.RuntimePlan) string {
	return strings.Join([]string{
		"project: " + p.ProjectID,
		"root: " + p.Root,
		"domain: " + p.Domain,
	}, "\n")
}
