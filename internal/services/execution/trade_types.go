package execution

type tradePlan struct {
	Symbol        string
	Direction     string
	Side          string
	Entry         float64
	StopLoss      float64
	TakeProfit    float64
	Quantity      float64
	SLDistance    float64
	SLDistancePct float64
	TPDistance    float64
	TPDistancePct float64
	RiskReward    float64
	TpSource      string
	EntryZoneType string
}
