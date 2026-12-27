package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

const personStateLifetime = 15 * time.Second

// personState is what decides if a person's sessions and keys still count.
type personState struct {
	Exists    bool
	Active    bool
	ValidFrom int64
}

type cachedPersonState struct {
	personState
	until time.Time
}

var personStates = struct {
	sync.Mutex
	byID map[int]cachedPersonState
}{byID: map[int]cachedPersonState{}}

func forgetPersonState(userID int) {
	personStates.Lock()
	delete(personStates.byID, userID)
	personStates.Unlock()
}

func readPersonState(userID int) (personState, error) {
	state := personState{Exists: true}
	err := DB.QueryRow(`SELECT COALESCE(sso_active, TRUE) AND (leaves_on IS NULL OR leaves_on >= CURRENT_DATE), sessions_valid_from FROM users WHERE id = $1`, userID).Scan(&state.Active, &state.ValidFrom)
	if errors.Is(err, sql.ErrNoRows) {
		return personState{}, nil
	}
	return state, err
}

var personStateLookup = readPersonState

// currentPersonState asks the database at most every 15 seconds for each person. When the
// database does not answer, the last known state is used so a short outage signs nobody out.
func currentPersonState(userID int) (personState, error) {
	now := time.Now()
	personStates.Lock()
	cached, known := personStates.byID[userID]
	personStates.Unlock()
	if known && now.Before(cached.until) {
		return cached.personState, nil
	}
	state, err := personStateLookup(userID)
	if err != nil {
		if known {
			return cached.personState, nil
		}
		return personState{}, fmt.Errorf("account check failed: %w", err)
	}
	personStates.Lock()
	if len(personStates.byID) > 20000 {
		personStates.byID = map[int]cachedPersonState{}
	}
	personStates.byID[userID] = cachedPersonState{state, now.Add(personStateLifetime)}
	personStates.Unlock()
	return state, nil
}

// personMayAct refuses a removed or turned-off person, and one whose last day is over.
func personMayAct(userID int) (personState, error) {
	if DB == nil {
		return personState{Exists: true, Active: true}, nil
	}
	state, err := currentPersonState(userID)
	if err != nil {
		return state, err
	}
	if !state.Exists || !state.Active {
		return state, fmt.Errorf("this account is not active")
	}
	return state, nil
}

// endOtherSessions refuses every session made before now. It returns a new one for this device.
func endOtherSessions(userID int) (string, error) {
	if _, err := DB.Exec(`UPDATE users SET sessions_valid_from = GREATEST(sessions_valid_from + 1, $2) WHERE id = $1`, userID, sessionNow().Unix()+1); err != nil {
		return "", err
	}
	forgetPersonState(userID)
	return generateToken(userID), nil
}

// sessionStart is the time to write in a new session: never before the person's oldest valid one.
func sessionStart(userID int) int64 {
	now := sessionNow().Unix()
	if DB == nil {
		return now
	}
	state, err := currentPersonState(userID)
	if err != nil {
		log.Printf("[Auth] session start: %v", err)
	}
	return max(now, state.ValidFrom)
}
