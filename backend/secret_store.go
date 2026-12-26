package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Saved secrets are locked with a master key that is used for nothing else. SECRET_MASTER_KEY is the
// current key. SECRET_MASTER_KEY_PREVIOUS stays set for one start after a change, so everything can be
// locked again with the new key.

const secretStorePrefix = "enc:store:v1:"

var errNoMasterKey = errors.New("Secrets can't be saved yet. The owner must set SECRET_MASTER_KEY on the server.")

// secretKeeper is the one interface for locking secrets. A cloud vault can replace the first version
// without a change in the features that use it.
type secretKeeper interface {
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
	Current(sealed string) bool // locked with the key in use now
}

type masterKeyKeeper struct{ keys [][]byte } // the first one is current

func masterKeys() [][]byte {
	keys := [][]byte{}
	for _, name := range []string{"SECRET_MASTER_KEY", "SECRET_MASTER_KEY_PREVIOUS"} {
		raw := strings.TrimSpace(os.Getenv(name))
		if name == "SECRET_MASTER_KEY" && len(raw) < 32 {
			return nil // A short key is treated as missing.
		}
		if len(raw) >= 32 {
			sum := sha256.Sum256([]byte("opstrellis-secret-store-v1:" + raw))
			keys = append(keys, sum[:])
		}
	}
	return keys
}

func currentSecretKeeper() (secretKeeper, error) {
	keys := masterKeys()
	if len(keys) == 0 {
		return nil, errNoMasterKey
	}
	return masterKeyKeeper{keys}, nil
}

func masterKeyReady() bool { return len(masterKeys()) > 0 }

func masterKeyID(key []byte) string {
	sum := sha256.Sum256(append([]byte("key-id:"), key...))
	return hex.EncodeToString(sum[:4])
}

func (k masterKeyKeeper) Seal(plain string) (string, error) {
	gcm, err := newGCM(k.keys[0])
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	id := masterKeyID(k.keys[0])
	return secretStorePrefix + id + ":" + base64.RawStdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), []byte(id))), nil
}

func (k masterKeyKeeper) Open(sealed string) (string, error) {
	id, body, ok := strings.Cut(strings.TrimPrefix(sealed, secretStorePrefix), ":")
	raw, err := base64.RawStdEncoding.DecodeString(body)
	if !ok || err != nil || !strings.HasPrefix(sealed, secretStorePrefix) {
		return "", errors.New("the saved secret is damaged")
	}
	for _, key := range k.keys {
		if masterKeyID(key) != id {
			continue
		}
		gcm, err := newGCM(key)
		if err != nil {
			return "", err
		}
		if len(raw) < gcm.NonceSize() {
			return "", errors.New("the saved secret is damaged")
		}
		plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(id))
		if err != nil {
			return "", errors.New("the saved secret could not be opened")
		}
		return string(plain), nil
	}
	return "", errors.New("the saved secret was locked with another master key")
}

func (k masterKeyKeeper) Current(sealed string) bool {
	return strings.HasPrefix(sealed, secretStorePrefix+masterKeyID(k.keys[0])+":")
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// sealWithMaster is used by the older Jira, Kubernetes and webhook code. It answers false while no
// master key is set, and that code keeps its own way until then.
func sealWithMaster(plain string) (string, bool, error) {
	keeper, err := currentSecretKeeper()
	if err != nil {
		return "", false, nil
	}
	sealed, err := keeper.Seal(plain)
	return sealed, true, err
}

func openFromStore(sealed string) (string, error) {
	keeper, err := currentSecretKeeper()
	if err != nil {
		return "", err
	}
	return keeper.Open(sealed)
}

func isStoreSealed(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), secretStorePrefix)
}

type sealedColumn struct{ Table, Key, Column string }

// sealedColumns are the places outside saved_secrets that hold a locked value.
var sealedColumns = []sealedColumn{
	{"jira_connection_secrets", "connection_id", "access_token_enc"},
	{"jira_connection_secrets", "connection_id", "refresh_token_enc"},
	{"jira_connection_secrets", "connection_id", "webhook_secret_enc"},
	{"jira_oauth_apps", "tenant_key", "client_secret_enc"},
	{"project_k8s_connections", "id", "auth_credential"},
	{"inbound_webhook_sources", "id", "secret"},
	{"outbound_webhooks", "id", "secret"},
	{"cloud_accounts", "id", "role_arn"},
	{"cloud_accounts", "id", "external_id"},
	{"cloud_accounts", "id", "secret_ref"},
	{"saved_secrets", "id", "sealed"},
}

func openAnySecret(value string) (plain string, locked bool, err error) {
	switch {
	case isStoreSealed(value):
		plain, err = openFromStore(value)
	case strings.HasPrefix(value, jiraSecretEncPrefix):
		plain, err = decryptJiraSecret(value)
	case strings.HasPrefix(value, k8sCredentialEncPrefix):
		plain, err = decryptK8sCredential(value)
	default:
		return "", false, nil
	}
	return plain, true, err
}

// moveSecretsToStore locks every saved secret with the current master key. The value from before is kept
// in secret_moves, so undoSecretMove can put it back. A secret that cannot be opened stays as it is.
func moveSecretsToStore() (moved, failed int, err error) {
	keeper, err := currentSecretKeeper()
	if err != nil {
		return 0, 0, err
	}
	for _, place := range sealedColumns {
		values, err := readSealed(place)
		if err != nil {
			return moved, failed, err
		}
		for id, old := range values {
			if keeper.Current(old) {
				continue
			}
			plain, locked, err := openAnySecret(old)
			if !locked {
				continue
			}
			if err != nil {
				failed++
				log.Printf("[Secrets] %s %s could not be opened, so it was not moved", place.Table, id)
				continue
			}
			next, err := keeper.Seal(plain)
			if err != nil {
				return moved, failed, err
			}
			if err := replaceSealed(place, id, old, next, true); err != nil {
				return moved, failed, err
			}
			moved++
		}
	}
	return moved, failed, nil
}

// undoSecretMove puts back the values from before the last move that were locked in the older way.
func undoSecretMove() (int, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT DISTINCT ON (place, record_key) place, record_key, before_value, after_value FROM secret_moves ORDER BY place, record_key, id DESC`)
	if err != nil {
		return 0, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	type move struct{ place, key, before, after string }
	moves := []move{}
	for rows.Next() {
		var m move
		if err := rows.Scan(&m.place, &m.key, &m.before, &m.after); err != nil {
			return 0, err
		}
		moves = append(moves, m)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	back := 0
	for _, m := range moves {
		for _, place := range sealedColumns {
			if place.Table+"."+place.Column != m.place || isStoreSealed(m.before) {
				continue
			}
			if err := replaceSealed(place, m.key, m.after, m.before, false); err != nil {
				return back, err
			}
			back++
		}
	}
	return back, nil
}

func readSealed(place sealedColumn) (map[string]string, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT ` + place.Key + `::text, ` + place.Column + ` FROM ` + place.Table + ` WHERE COALESCE(` + place.Column + `, '') <> ''`)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, value string
		if err := rows.Scan(&id, &value); err != nil {
			return nil, err
		}
		out[id] = value
	}
	return out, rows.Err()
}

func replaceSealed(place sealedColumn, id, old, next string, remember bool) error {
	ctx, cancel := dbTimeoutContext()
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// The old value is part of the condition, so a secret that was replaced meanwhile is left alone.
	res, err := tx.ExecContext(ctx, `UPDATE `+place.Table+` SET `+place.Column+` = $3 WHERE `+place.Key+`::text = $1 AND `+place.Column+` = $2`, id, old, next)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 && remember {
		if _, err := tx.ExecContext(ctx, `INSERT INTO secret_moves (place, record_key, before_value, after_value) VALUES ($1,$2,$3,$4)`, place.Table+"."+place.Column, id, old, next); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// lockSavedSecretsAtStart runs once at start, after the tables are ready.
func lockSavedSecretsAtStart() {
	if !masterKeyReady() {
		log.Println("[Secrets] SECRET_MASTER_KEY is not set. Older connections keep working, but new keys can't be saved in the secret store")
		return
	}
	moved, failed, err := moveSecretsToStore()
	if err != nil {
		log.Printf("[Secrets] moving to the secret store stopped: %v", err)
	}
	if moved+failed > 0 {
		log.Printf("[Secrets] %d moved to the current master key, %d could not be opened", moved, failed)
	}
}

type savedSecret struct {
	ID         int        `json:"id"`
	ProjectID  int        `json:"project_id"`
	Name       string     `json:"name"`
	Purpose    string     `json:"purpose"`
	OwnerID    int        `json:"owner_id"`
	Owner      string     `json:"owner"`
	CreatedAt  time.Time  `json:"created_at"`
	ReplacedAt *time.Time `json:"replaced_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	EndsAt     *time.Time `json:"ends_at"`
	Ended      bool       `json:"ended"`
}

func saveSecret(userID, projectID int, name, purpose, value string, endsAt *time.Time) (int, error) {
	name, purpose, value = strings.TrimSpace(name), strings.TrimSpace(purpose), strings.TrimSpace(value)
	if projectID <= 0 || name == "" || purpose == "" || value == "" {
		return 0, errors.New("Choose a project and fill in the name, the purpose and the secret.")
	}
	if len(name) > 120 || len(purpose) > 300 || len(value) > 64<<10 {
		return 0, errors.New("The name, purpose or secret is too long.")
	}
	keeper, err := currentSecretKeeper()
	if err != nil {
		return 0, err
	}
	sealed, err := keeper.Seal(value)
	if err != nil {
		return 0, err
	}
	id := 0
	err = queryRowContext(`INSERT INTO saved_secrets (project_id, name, purpose, owner_id, sealed, ends_at) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, projectID, name, purpose, userID, sealed, endsAt).Scan(&id)
	if isUniqueViolation(err) {
		return 0, errors.New("This project already has a secret with this name. Replace that one.")
	}
	return id, err
}

// useSecret opens a secret for the server. The use is recorded first, and a use that can't be recorded is refused.
func useSecret(id, projectID, userID int, usedFor string) (string, error) {
	var sealed string
	var ends sql.NullTime
	if err := queryRowContext(`SELECT sealed, ends_at FROM saved_secrets WHERE id = $1 AND project_id = $2`, id, projectID).Scan(&sealed, &ends); err != nil {
		return "", errors.New("the saved secret was not found in this project")
	}
	if ends.Valid && time.Now().After(ends.Time) {
		return "", errors.New("the saved secret has passed its end date")
	}
	plain, err := openFromStore(sealed)
	if err != nil {
		return "", err
	}
	if _, err := execContext(`INSERT INTO saved_secret_uses (secret_id, user_id, used_for) VALUES ($1,$2,$3)`, id, userID, usedFor); err != nil {
		return "", fmt.Errorf("the use could not be recorded: %w", err)
	}
	if _, err := execContext(`UPDATE saved_secrets SET last_used_at = CURRENT_TIMESTAMP WHERE id = $1`, id); err != nil {
		log.Printf("[Secrets] last use of %d was not saved: %v", id, err)
	}
	return plain, nil
}

func listSavedSecrets(userID int) ([]savedSecret, error) {
	seeAll, ids, err := visibleServiceProjectIDs(userID)
	if err != nil {
		return nil, err
	}
	where, args := vulnProjectFilter(seeAll, ids, "s.project_id", nil)
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT s.id, s.project_id, s.name, s.purpose, s.owner_id, COALESCE(u.username, ''), s.created_at, s.replaced_at, s.last_used_at, s.ends_at, COALESCE(s.ends_at < CURRENT_TIMESTAMP, FALSE)
		FROM saved_secrets s LEFT JOIN users u ON u.id = s.owner_id WHERE TRUE `+where+` ORDER BY s.name, s.id LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []savedSecret{}
	for rows.Next() {
		var s savedSecret
		if err := rows.Scan(&s.ID, &s.ProjectID, &s.Name, &s.Purpose, &s.OwnerID, &s.Owner, &s.CreatedAt, &s.ReplacedAt, &s.LastUsedAt, &s.EndsAt, &s.Ended); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// savedSecretsHandler: GET, POST /api/devops/secrets and PUT, DELETE /api/devops/secrets/{id}. No answer holds a secret.
func savedSecretsHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	userID, ok := requireDevopsManager(w, r)
	if !ok {
		return
	}
	id, _ := strconv.Atoi(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/devops/secrets"), "/"))
	if r.Method == http.MethodGet && id == 0 {
		items, err := listSavedSecrets(userID)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The saved keys could not be read.", err)
			return
		}
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "secrets": items, "ready": masterKeyReady()})
		return
	}
	var body struct {
		ProjectID int        `json:"project_id"`
		Name      string     `json:"name"`
		Purpose   string     `json:"purpose"`
		Value     string     `json:"value"`
		EndsAt    *time.Time `json:"ends_at"`
	}
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
			return
		}
	}
	project := body.ProjectID
	if id > 0 && queryRowContext(`SELECT project_id FROM saved_secrets WHERE id = $1`, id).Scan(&project) != nil {
		writeAPIError(w, r, http.StatusNotFound, "This saved key was not found.", nil)
		return
	}
	if !vulnProjectVisibleToUser(userID, project) {
		writeAPIError(w, r, http.StatusNotFound, "This saved key was not found.", nil)
		return
	}
	action := ""
	switch {
	case r.Method == http.MethodPost && id == 0:
		saved, err := saveSecret(userID, project, body.Name, body.Purpose, body.Value, body.EndsAt)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, err.Error(), nil)
			return
		}
		id, action = saved, "secret_saved"
	case r.Method == http.MethodPut && id > 0:
		keeper, err := currentSecretKeeper()
		if err != nil || strings.TrimSpace(body.Value) == "" {
			writeAPIError(w, r, http.StatusBadRequest, firstNonEmpty(errorText(err), "Enter the new secret."), nil)
			return
		}
		sealed, err := keeper.Seal(strings.TrimSpace(body.Value))
		if err == nil {
			_, err = execContext(`UPDATE saved_secrets SET sealed = $2, replaced_at = CURRENT_TIMESTAMP, ends_at = COALESCE($3, ends_at) WHERE id = $1`, id, sealed, body.EndsAt)
		}
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "The new secret could not be saved.", err)
			return
		}
		action = "secret_replaced"
	case r.Method == http.MethodDelete && id > 0:
		if _, err := execContext(`DELETE FROM saved_secrets WHERE id = $1`, id); err != nil {
			writeAPIError(w, r, http.StatusConflict, "This saved key is still in use, so it was not deleted.", err)
			return
		}
		action = "secret_deleted"
	default:
		writeMethodNotAllowed(w, r)
		return
	}
	AppendAuditLog(&userID, action, "saved_secret", strconv.Itoa(id), "")
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "id": id})
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// saveOrLog is for a write that must not stop the work, but whose failure must be seen.
func saveOrLog(what, query string, args ...any) {
	if DB == nil {
		return
	}
	if _, err := execContext(query, args...); err != nil {
		log.Printf("%s was not saved: %v", what, err)
	}
}
