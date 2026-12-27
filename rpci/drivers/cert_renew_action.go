package drivers

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"fmt"
	"strings"
	"time"

	"lighthouse-flow-go/rpci/engine/actions"
	lf "lighthouse-flow-go/protos"
)

// RegisterCertRenewActions registers all cert-renew local DB actions.
// Call from main.go after the DB connection is ready.
func RegisterCertRenewActions(db *sql.DB) {
	actions.RegisterAction("local_judge", actions.ActionTypeTrigger, localJudge)
	actions.RegisterAction("check_if_external", actions.ActionTypeTrigger, checkIfExternal)
	actions.RegisterAction("update_cert_name", actions.ActionTypeTrigger, updateCertName)
	actions.RegisterAction("get_cert_sn_and_expired_time", actions.ActionTypeTrigger, getCertSnAndExpiredTime)

	actions.RegisterAction("check_if_request_cert_apply", actions.ActionTypeTrigger, makeCheckIfRequestCertApply(db))
	actions.RegisterAction("record_init_info", actions.ActionTypeTrigger, makeRecordInitInfo(db))
	actions.RegisterAction("record_new_cert_name", actions.ActionTypeTrigger, makeRecordNewCertName(db))
	actions.RegisterAction("record_after_apply_cert", actions.ActionTypeTrigger, makeRecordAfterApplyCert(db))
	actions.RegisterAction("record_replica_host", actions.ActionTypeTrigger, makeRecordReplicaHost(db))
	actions.RegisterAction("record_after_cert_imported", actions.ActionTypeTrigger, makeRecordAfterCertImported(db))
	actions.RegisterAction("record_after_cert_activated", actions.ActionTypeTrigger, makeRecordAfterCertActivated(db))

	actions.RegisterAction("get_info_before_import_pk", actions.ActionTypeTrigger, makeGetInfoBeforeImportPk(db))
	actions.RegisterAction("check_if_this_host_cert_updated", actions.ActionTypeTrigger, makeCheckIfThisHostCertUpdated(db))
	actions.RegisterAction("check_if_need_import_pk", actions.ActionTypeTrigger, makeCheckIfNeedImportPk(db))
	actions.RegisterAction("get_new_cert_from_record_table", actions.ActionTypeTrigger, makeGetNewCertFromRecordTable(db))
}

// ── pure logic (no DB) ────────────────────────────────────────────────────────

func localJudge(_ context.Context, _ map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	return map[string]any{}, nil
}

// checkIfExternal returns is_external=true when the cert issuer does NOT contain "ebay"
// (case-insensitive). Replaces the legacy local_judge + Python `in`/`not in` conditions
// in the DB template, which the Go formula resolver cannot evaluate.
func checkIfExternal(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	issuer, _ := inputs["issuer"].(string)
	isExternal := !strings.Contains(strings.ToLower(issuer), "ebay")
	return map[string]any{"is_external": isExternal}, nil
}

// updateCertName generates "{cert_name}-{YYYY-MM}.crt".
// Matches Python: f"{cert_name}-{date.today().strftime('%Y-%m')}.crt"
func updateCertName(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	certName, _ := inputs["cert_name"].(string)
	newName := fmt.Sprintf("%s-%s.crt", certName, time.Now().Format("2006-01"))
	return map[string]any{"new_cert_name": newName}, nil
}

// getCertSnAndExpiredTime parses a PEM cert and returns the serial number
// formatted as colon-separated hex pairs and the expiry time as ISO string.
// Matches Python: hex(cert.serial_number)[2:].lower() split into pairs joined by ":"
func getCertSnAndExpiredTime(_ context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
	certContent, _ := inputs["cert_content"].(string)
	sn, expiry, err := parseCertInfo(certContent)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"serial_number": sn,
		"expired_time":  expiry,
	}, nil
}

// parseCertInfo is the internal helper used by getCertSnAndExpiredTime and
// makeRecordAfterApplyCert — parses PEM, returns (serialNumber, expiredTime, err).
func parseCertInfo(certContent string) (string, string, error) {
	block, _ := pem.Decode([]byte(certContent))
	if block == nil {
		return "", "", fmt.Errorf("parseCertInfo: failed to decode PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", "", fmt.Errorf("parseCertInfo: %w", err)
	}

	// Format serial number as colon-separated lowercase hex pairs.
	// Matches Python: hex(cert.serial_number)[2:].lower() → split into 2-char chunks → join with ":"
	hexStr := fmt.Sprintf("%x", cert.SerialNumber)
	pairs := make([]string, 0, len(hexStr)/2+1)
	for i := 0; i < len(hexStr); i += 2 {
		pairs = append(pairs, hexStr[i:min(i+2, len(hexStr))])
	}
	serialNumber := strings.Join(pairs, ":")

	// cert.NotAfter is UTC. Python uses naive datetime isoformat → "2024-05-16T04:44:34".
	expiredTime := cert.NotAfter.UTC().Format("2006-01-02T15:04:05")

	return serialNumber, expiredTime, nil
}

// ── DB actions ────────────────────────────────────────────────────────────────

// check_if_request_cert_apply checks if a CertRenewRecord exists for this serial_number.
// First time: creates the record and returns if_request_cert_apply=false.
// Same workflow (retry): returns false.
// Different workflow (multiple-region): returns true (cert already being renewed by another workflow).
func makeCheckIfRequestCertApply(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, detail *lf.WorkflowDetail) (map[string]any, error) {
		serialNumber, _ := inputs["serial_number"].(string)
		workflowID := detail.Workflow.ID

		var recordWorkflowID int64
		err := db.QueryRowContext(ctx,
			`SELECT workflow_id FROM cert_renew_certrenewrecord WHERE old_serial_number=? LIMIT 1`,
			serialNumber,
		).Scan(&recordWorkflowID)

		if err == sql.ErrNoRows {
			// First time — create the record with defaults matching Python model.
			_, err = db.ExecContext(ctx, `
				INSERT INTO cert_renew_certrenewrecord
				  (old_serial_number, new_serial_number, cert_content, old_cert_name,
				   new_cert_name, latest_cr_number, reserved_field, workflow_id, created_at, last_updated)
				VALUES (?, 'collecting', '', '', 'generating', '', '{}', ?, NOW(), NOW())`,
				serialNumber, workflowID,
			)
			if err != nil {
				return nil, fmt.Errorf("check_if_request_cert_apply: insert record: %w", err)
			}
			return map[string]any{"if_request_cert_apply": false}, nil
		}
		if err != nil {
			return nil, fmt.Errorf("check_if_request_cert_apply: query: %w", err)
		}

		// Record exists from a different workflow → multiple-region case.
		if recordWorkflowID != workflowID {
			return map[string]any{"if_request_cert_apply": true}, nil
		}
		// Same workflow → retry.
		return map[string]any{"if_request_cert_apply": false}, nil
	}
}

// record_init_info updates the CertRenewRecord with old_cert_name + old_expired_time,
// then upserts a CertRenewHost (role=source) for this workflow.
func makeRecordInitInfo(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, detail *lf.WorkflowDetail) (map[string]any, error) {
		hostname, _ := inputs["hostname"].(string)
		serialNumber, _ := inputs["serial_number"].(string)
		oldCertName, _ := inputs["old_cert_name"].(string)
		oldExpireTime, _ := inputs["old_expire_time"].(string)
		workflowID := detail.Workflow.ID

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, fmt.Errorf("record_init_info: begin tx: %w", err)
		}
		defer tx.Rollback() //nolint:errcheck

		_, err = tx.ExecContext(ctx, `
			UPDATE cert_renew_certrenewrecord
			SET old_cert_name=?, old_expired_time=?, last_updated=NOW()
			WHERE old_serial_number=? AND workflow_id=?`,
			oldCertName, oldExpireTime, serialNumber, workflowID,
		)
		if err != nil {
			return nil, fmt.Errorf("record_init_info: update record: %w", err)
		}

		var recordID int64
		err = tx.QueryRowContext(ctx,
			`SELECT id FROM cert_renew_certrenewrecord WHERE old_serial_number=? AND workflow_id=? LIMIT 1`,
			serialNumber, workflowID,
		).Scan(&recordID)
		if err != nil {
			return nil, fmt.Errorf("record_init_info: fetch record id: %w", err)
		}

		// Upsert host — workflow_id is a OneToOneField so it's the unique key.
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cert_renew_certrenewhost
			  (hostname, status, role, cert_renew_record_id, workflow_id, reserved_field, created_at, last_updated)
			VALUES (?, 'in_progress', 'source', ?, ?, '{}', NOW(), NOW())
			ON DUPLICATE KEY UPDATE hostname=VALUES(hostname), last_updated=NOW()`,
			hostname, recordID, workflowID,
		)
		if err != nil {
			return nil, fmt.Errorf("record_init_info: upsert host: %w", err)
		}

		return map[string]any{"status": "recorded"}, tx.Commit()
	}
}

// record_new_cert_name writes the new_cert_name back to the CertRenewRecord.
func makeRecordNewCertName(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		serialNumber, _ := inputs["serial_number"].(string)
		newCertName, _ := inputs["new_cert_name"].(string)

		_, err := db.ExecContext(ctx, `
			UPDATE cert_renew_certrenewrecord
			SET new_cert_name=?, last_updated=NOW()
			WHERE old_serial_number=?`,
			newCertName, serialNumber,
		)
		if err != nil {
			return nil, fmt.Errorf("record_new_cert_name: %w", err)
		}
		return map[string]any{"status": "recorded"}, nil
	}
}

// record_after_apply_cert parses the new cert PEM, extracts serial + expiry,
// then stores cert_content, new_serial_number, and new_expired_time on the record.
func makeRecordAfterApplyCert(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		serialNumber, _ := inputs["serial_number"].(string)
		certContent, _ := inputs["cert_content"].(string)

		newSerialNumber, expiredTime, err := parseCertInfo(certContent)
		if err != nil {
			return nil, fmt.Errorf("record_after_apply_cert: %w", err)
		}

		_, err = db.ExecContext(ctx, `
			UPDATE cert_renew_certrenewrecord
			SET cert_content=?, new_serial_number=?, new_expired_time=?, last_updated=NOW()
			WHERE old_serial_number=?`,
			certContent, newSerialNumber, expiredTime, serialNumber,
		)
		if err != nil {
			return nil, fmt.Errorf("record_after_apply_cert: update record: %w", err)
		}
		return map[string]any{"status": "recorded"}, nil
	}
}

// record_replica_host upserts a CertRenewHost with role=replica for this workflow.
func makeRecordReplicaHost(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, detail *lf.WorkflowDetail) (map[string]any, error) {
		hostname, _ := inputs["hostname"].(string)
		serialNumber, _ := inputs["serial_number"].(string)
		workflowID := detail.Workflow.ID

		var recordID int64
		err := db.QueryRowContext(ctx,
			`SELECT id FROM cert_renew_certrenewrecord WHERE old_serial_number=? LIMIT 1`,
			serialNumber,
		).Scan(&recordID)
		if err != nil {
			return nil, fmt.Errorf("record_replica_host: fetch record: %w", err)
		}

		_, err = db.ExecContext(ctx, `
			INSERT INTO cert_renew_certrenewhost
			  (hostname, status, role, cert_renew_record_id, workflow_id, reserved_field, created_at, last_updated)
			VALUES (?, 'in_progress', 'replica', ?, ?, '{}', NOW(), NOW())
			ON DUPLICATE KEY UPDATE hostname=VALUES(hostname), role=VALUES(role), last_updated=NOW()`,
			hostname, recordID, workflowID,
		)
		if err != nil {
			return nil, fmt.Errorf("record_replica_host: upsert host: %w", err)
		}
		return map[string]any{"status": "recorded"}, nil
	}
}

// record_after_cert_imported marks the CertRenewHost as done and timestamps
// latest_host_cert_imported_at on the record. Matches Python's transaction.atomic() block.
func makeRecordAfterCertImported(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		hostname, _ := inputs["hostname"].(string)
		serialNumber, _ := inputs["serial_number"].(string)

		var hostID, recordID int64
		err := db.QueryRowContext(ctx, `
			SELECT h.id, h.cert_renew_record_id
			FROM cert_renew_certrenewhost h
			JOIN cert_renew_certrenewrecord r ON h.cert_renew_record_id = r.id
			WHERE h.hostname=? AND r.old_serial_number=?
			LIMIT 1`,
			hostname, serialNumber,
		).Scan(&hostID, &recordID)
		if err != nil {
			return nil, fmt.Errorf("record_after_cert_imported: find host: %w", err)
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, fmt.Errorf("record_after_cert_imported: begin tx: %w", err)
		}
		defer tx.Rollback() //nolint:errcheck

		_, err = tx.ExecContext(ctx,
			`UPDATE cert_renew_certrenewhost SET status='done', last_updated=NOW() WHERE id=?`,
			hostID,
		)
		if err != nil {
			return nil, fmt.Errorf("record_after_cert_imported: update host: %w", err)
		}

		_, err = tx.ExecContext(ctx, `
			UPDATE cert_renew_certrenewrecord
			SET latest_host_cert_imported_at=?, last_updated=NOW()
			WHERE id=?`,
			time.Now(), recordID,
		)
		if err != nil {
			return nil, fmt.Errorf("record_after_cert_imported: update record: %w", err)
		}

		return map[string]any{"status": "recorded"}, tx.Commit()
	}
}

// record_after_cert_activated marks the CertRenewHost as done, timestamps
// latest_host_cert_activated_at, and writes the CR number. Matches Python's transaction.atomic().
func makeRecordAfterCertActivated(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		hostname, _ := inputs["hostname"].(string)
		serialNumber, _ := inputs["serial_number"].(string)
		crNumber, _ := inputs["cr_number"].(string)

		var hostID, recordID int64
		err := db.QueryRowContext(ctx, `
			SELECT h.id, h.cert_renew_record_id
			FROM cert_renew_certrenewhost h
			JOIN cert_renew_certrenewrecord r ON h.cert_renew_record_id = r.id
			WHERE h.hostname=? AND r.old_serial_number=?
			LIMIT 1`,
			hostname, serialNumber,
		).Scan(&hostID, &recordID)
		if err != nil {
			return nil, fmt.Errorf("record_after_cert_activated: find host: %w", err)
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, fmt.Errorf("record_after_cert_activated: begin tx: %w", err)
		}
		defer tx.Rollback() //nolint:errcheck

		_, err = tx.ExecContext(ctx,
			`UPDATE cert_renew_certrenewhost SET status='done', last_updated=NOW() WHERE id=?`,
			hostID,
		)
		if err != nil {
			return nil, fmt.Errorf("record_after_cert_activated: update host: %w", err)
		}

		_, err = tx.ExecContext(ctx, `
			UPDATE cert_renew_certrenewrecord
			SET latest_host_cert_activated_at=?, latest_cr_number=?, last_updated=NOW()
			WHERE id=?`,
			time.Now(), crNumber, recordID,
		)
		if err != nil {
			return nil, fmt.Errorf("record_after_cert_activated: update record: %w", err)
		}

		return map[string]any{"status": "recorded"}, tx.Commit()
	}
}

// ── read-only DB lookups ──────────────────────────────────────────────────────

// get_info_before_import_pk returns the SOURCE host's hostname and new_cert_name
// from the CertRenewRecord identified by old_serial_number.
func makeGetInfoBeforeImportPk(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		serialNumber, _ := inputs["serial_number"].(string)

		var srcHost, newCertName string
		err := db.QueryRowContext(ctx, `
			SELECT h.hostname, r.new_cert_name
			FROM cert_renew_certrenewhost h
			JOIN cert_renew_certrenewrecord r ON h.cert_renew_record_id = r.id
			WHERE r.old_serial_number=? AND h.role='source'
			LIMIT 1`,
			serialNumber,
		).Scan(&srcHost, &newCertName)
		if err != nil {
			return nil, fmt.Errorf("get_info_before_import_pk: %w", err)
		}
		return map[string]any{"src_host": srcHost, "new_cert_name": newCertName}, nil
	}
}

// check_if_this_host_cert_updated returns true if another workflow has already
// marked this host's cert as done — i.e. a different workflow already renewed
// the cert for this hostname.
func makeCheckIfThisHostCertUpdated(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, detail *lf.WorkflowDetail) (map[string]any, error) {
		hostname, _ := inputs["hostname"].(string)
		serialNumber, _ := inputs["serial_number"].(string)
		workflowID := detail.Workflow.ID

		var recordID int64
		err := db.QueryRowContext(ctx,
			`SELECT id FROM cert_renew_certrenewrecord WHERE old_serial_number=? LIMIT 1`,
			serialNumber,
		).Scan(&recordID)
		if err == sql.ErrNoRows {
			return map[string]any{"if_this_host_cert_updated": false}, nil
		}
		if err != nil {
			return nil, fmt.Errorf("check_if_this_host_cert_updated: find record: %w", err)
		}

		var hostWorkflowID int64
		err = db.QueryRowContext(ctx, `
			SELECT workflow_id FROM cert_renew_certrenewhost
			WHERE cert_renew_record_id=? AND hostname=? AND status='done'
			LIMIT 1`,
			recordID, hostname,
		).Scan(&hostWorkflowID)
		if err == sql.ErrNoRows {
			return map[string]any{"if_this_host_cert_updated": false}, nil
		}
		if err != nil {
			return nil, fmt.Errorf("check_if_this_host_cert_updated: find host: %w", err)
		}

		// Done by a different workflow → another host already renewed this cert.
		if hostWorkflowID != workflowID {
			return map[string]any{"if_this_host_cert_updated": true}, nil
		}
		return map[string]any{"if_this_host_cert_updated": false}, nil
	}
}

// check_if_need_import_pk returns true if this host is a REPLICA (needs the private
// key copied from the source host). SOURCE hosts generate the key themselves.
func makeCheckIfNeedImportPk(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		serialNumber, _ := inputs["serial_number"].(string)
		hostname, _ := inputs["hostname"].(string)

		var role string
		err := db.QueryRowContext(ctx, `
			SELECT h.role
			FROM cert_renew_certrenewhost h
			JOIN cert_renew_certrenewrecord r ON h.cert_renew_record_id = r.id
			WHERE r.old_serial_number=? AND h.hostname=?
			LIMIT 1`,
			serialNumber, hostname,
		).Scan(&role)
		if err != nil {
			return nil, fmt.Errorf("check_if_need_import_pk: %w", err)
		}
		return map[string]any{"if_need_import_pk": role != "source"}, nil
	}
}

// get_new_cert_from_record_table reads cert_content and new_cert_name from the
// CertRenewRecord — called by the replica workflow to get the cert the source applied.
//
// Sentinel values set at record-creation time: cert_content="" and new_cert_name="generating".
// The DB template branches on `!= None` / `== None` (Python-style conditions). In Python,
// Django ORM returns None for empty fields; in Go, MySQL Scan returns "". To make the same
// condition work without changing the shared template, we return nil (→ "None" via
// toComparableString) for any sentinel/empty value, mirroring Python's None behaviour.
func makeGetNewCertFromRecordTable(db *sql.DB) actions.ActionFunc {
	return func(ctx context.Context, inputs map[string]any, _ *lf.WorkflowDetail) (map[string]any, error) {
		serialNumber, _ := inputs["serial_number"].(string)

		var certContent, newCertName string
		err := db.QueryRowContext(ctx,
			`SELECT cert_content, new_cert_name FROM cert_renew_certrenewrecord WHERE old_serial_number=? LIMIT 1`,
			serialNumber,
		).Scan(&certContent, &newCertName)
		if err != nil {
			return nil, fmt.Errorf("get_new_cert_from_record_table: %w", err)
		}

		// Return nil for sentinel/empty values so the formula resolver converts them to
		// "None" — matching what Python's ORM would return for an unset field.
		var certContentOut, certNameOut any
		if certContent != "" && certContent != "collecting" {
			certContentOut = certContent
		}
		if newCertName != "" && newCertName != "generating" {
			certNameOut = newCertName
		}
		certReady := certContentOut != nil && certNameOut != nil
		return map[string]any{
			"new_cert_content": certContentOut,
			"new_cert_name":    certNameOut,
			"cert_ready":       certReady,
		}, nil
	}
}
