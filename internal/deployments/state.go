package deployments

import "fmt"

type Status string

const (
	Queued         Status = "queued"
	Building       Status = "building"
	Starting       Status = "starting"
	HealthChecking Status = "health_checking"
	Healthy        Status = "healthy"
	Promoted       Status = "promoted"
	Failed         Status = "failed"
	Cancelled      Status = "cancelled"
	RolledBack     Status = "rolled_back"
	Superseded     Status = "superseded"
)

var transitions = map[Status]map[Status]bool{
	Queued:         {Building: true, Cancelled: true},
	Building:       {Starting: true, Failed: true, Cancelled: true, Queued: true},
	Starting:       {HealthChecking: true, Failed: true, Cancelled: true, Queued: true},
	HealthChecking: {Healthy: true, Failed: true, Cancelled: true, Queued: true},
	Healthy:        {Promoted: true, Failed: true, Queued: true},
	Promoted:       {Superseded: true},
	Failed:         {}, Cancelled: {}, RolledBack: {}, Superseded: {},
}

func CanTransition(from, to Status) bool {
	return transitions[from][to]
}

func Transition(from, to Status) (Status, error) {
	if !CanTransition(from, to) {
		return from, fmt.Errorf("invalid deployment transition: %s -> %s", from, to)
	}
	return to, nil
}
