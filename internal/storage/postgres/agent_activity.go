package postgres

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// AgentCounts counts seats and work separately. A command without an
// active session occupies node resources but no model seat.
type AgentCounts struct {
	Active    int            `json:"active"`
	Queued    int            `json:"queued"`
	Finished  int            `json:"finished"`
	Failed    int            `json:"failed"`
	Recovery  int            `json:"recovery_required"`
	WaitMS    int64          `json:"wait_ms"`
	WorkMS    int64          `json:"work_ms"`
	Waiting   map[string]int `json:"waiting"`
	Roles     map[string]int `json:"active_roles"`
	Resources map[string]int `json:"resources"`
}

type AgentQueue struct {
	MaxActiveAgents  int  `json:"max_active_agents"`
	MaxModelRequests int  `json:"max_model_requests"`
	ReviewWorkflow   bool `json:"review_workflow"`
	AgentCounts
	Nodes []AgentNode `json:"nodes"`
}

type AgentNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	AgentCounts
}

type activityWork struct {
	Node, Name, Resource, State, Reason, Role string
	Model                                     bool
	Count                                     int
	Wait, Work                                int64
}

func newAgentCounts() AgentCounts {
	return AgentCounts{Waiting: map[string]int{}, Roles: map[string]int{}, Resources: map[string]int{}}
}

func (v *AgentCounts) add(row activityWork) {
	v.WaitMS += row.Wait
	v.WorkMS += row.Work
	switch row.State {
	case nodeproto.WorkRunning, nodeproto.WorkRecovery:
		if row.Model {
			v.Active += row.Count
		}
		if row.State == nodeproto.WorkRecovery {
			v.Recovery += row.Count
		}
		v.Roles[row.Role] += row.Count
		v.Resources[row.Resource] += row.Count
	case nodeproto.WorkQueued:
		v.Queued += row.Count
		v.Waiting[row.Reason] += row.Count
	default:
		v.Finished += row.Count
		if row.State == nodeproto.WorkFailed {
			v.Failed += row.Count
		}
	}
}

func runAgentCounts(raw []byte) (*AgentCounts, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var rows []activityWork
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	v := newAgentCounts()
	for _, row := range rows {
		v.add(row)
	}
	return &v, nil
}

// Aggregate only current-generation work. The enclosing statement also
// reads the run's progress. Idle projects need no additional DB request.
const workColumns = `w.resource,w.state,coalesce(w.reason,'') AS reason,w.role,
 w.connection_sha256 IS NOT NULL AS model,count(*) AS count,
 greatest(0,round(sum(extract(epoch FROM(coalesce(w.started_at,w.finished_at,statement_timestamp())-w.queued_at)))*1000))::bigint AS wait,
 greatest(0,round(sum(extract(epoch FROM(coalesce(w.finished_at,statement_timestamp())-w.started_at)))*1000))::bigint AS work`

const runAgentActivitySQL = `CASE WHEN x.analysis_revision IS NOT NULL THEN
  (SELECT coalesce(json_agg(row),'[]'::json) FROM (SELECT ` + workColumns + `
    FROM agent_work w WHERE w.run_id=x.id AND w.epoch=x.lease_epoch
    GROUP BY 1,2,3,4,5) row) END`

// AgentQueueStatus is administrator-only. There are no project names,
// model endpoints, source paths, task keys or user IDs in this view.
func (s *Store) AgentQueueStatus(ctx context.Context) (AgentQueue, error) {
	var raw []byte
	out := AgentQueue{Nodes: []AgentNode{}, AgentCounts: newAgentCounts()}
	err := s.pool.QueryRow(ctx, `SELECT max_active_agents,max_model_requests,review_workflow,
 (SELECT coalesce(json_agg(row),'[]'::json) FROM (SELECT n.id::text AS node,n.name,`+workColumns+`
   FROM agent_work w JOIN attempts a ON a.id=w.attempt_id JOIN nodes n ON n.id=a.node_id
   WHERE w.state IN ('running','queued','recovery_required')
   GROUP BY 1,2,3,4,5,6,7) row) FROM scheduler_limits WHERE singleton`).
		Scan(&out.MaxActiveAgents, &out.MaxModelRequests, &out.ReviewWorkflow, &raw)
	if err != nil {
		return out, classify(err)
	}
	var rows []activityWork
	if err = json.Unmarshal(raw, &rows); err != nil {
		return out, err
	}
	byID := map[string]*AgentNode{}
	for _, row := range rows {
		n := byID[row.Node]
		if n == nil {
			n = &AgentNode{ID: row.Node, Name: row.Name, AgentCounts: newAgentCounts()}
			byID[row.Node] = n
		}
		n.add(row)
		out.add(row)
	}
	for _, n := range byID {
		out.Nodes = append(out.Nodes, *n)
	}
	slices.SortFunc(out.Nodes, func(a, b AgentNode) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return out, nil
}
