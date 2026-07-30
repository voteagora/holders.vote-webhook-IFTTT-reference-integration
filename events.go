package main

// These types include only the holders.vote vote webhook fields this client uses.
type Community struct {
	ENSName string `json:"ensName"`
}

type VoteData struct {
	Target    string `json:"target"`
	TargetID  string `json:"targetId"`
	Direction int    `json:"direction"`
}

type VoteEvent struct {
	Event     string    `json:"event"`
	Community Community `json:"community"`
	Data      VoteData  `json:"data"`
}
