package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/result"
)

var ErrResultRecordNotFound = errors.New("Quant result record not found")

type quantResultRecordReader interface {
	GetRecord(ctx context.Context, resultID string) (result.Record, error)
}

// MySQLResultReader 先验证 Researchflow Run 与 Stage Output 的明确关联，再读取不可变结果。
type MySQLResultReader struct {
	records      quantResultRecordReader
	associations quantapplication.ResultAssociationVerifier
}

func NewMySQLResultReader(records quantResultRecordReader, associations quantapplication.ResultAssociationVerifier) (*MySQLResultReader, error) {
	if records == nil || associations == nil {
		return nil, quantapplication.ErrInvalidGetResultRequest
	}
	return &MySQLResultReader{records: records, associations: associations}, nil
}

var _ quantapplication.ResultRecordReader = (*MySQLResultReader)(nil)

func (reader *MySQLResultReader) ReadForRun(ctx context.Context, runRef, resultID string) (result.Record, error) {
	if reader == nil || reader.records == nil || reader.associations == nil || ctx == nil ||
		!validAuditRunRef(runRef) || !validQuantResultRef(resultID) {
		return result.Record{}, quantapplication.ErrInvalidGetResultRequest
	}
	if err := ctx.Err(); err != nil {
		return result.Record{}, err
	}
	if err := reader.associations.VerifyResultAssociation(ctx, runRef, resultID); err != nil {
		if errors.Is(err, quantapplication.ErrResultAssociationNotFound) {
			return result.Record{}, quantapplication.ErrResultAssociationNotFound
		}
		return result.Record{}, errors.Join(quantapplication.ErrAuthorizationUnavailable, err)
	}
	if err := ctx.Err(); err != nil {
		return result.Record{}, err
	}
	record, err := reader.records.GetRecord(ctx, resultID)
	if err != nil {
		return result.Record{}, errors.Join(quantapplication.ErrAuthorizationUnavailable, err)
	}
	record, err = record.ValidatedSnapshot()
	if err != nil || record.Manifest.ResultID != resultID {
		return result.Record{}, quantapplication.ErrInvalidStoredRecord
	}
	return record, nil
}

// GetRecord 读取并验证一条不可变 Quant 结果记录。
func (repository *MySQLRepository) GetRecord(ctx context.Context, resultID string) (result.Record, error) {
	if repository == nil || repository.db == nil || ctx == nil || !validQuantResultRef(resultID) {
		return result.Record{}, ErrInvalidRepository
	}
	if err := ctx.Err(); err != nil {
		return result.Record{}, err
	}
	var manifestFingerprint, resultFingerprint string
	var manifestJSON, payloadJSON []byte
	err := repository.db.QueryRowContext(ctx, "SELECT manifest_fingerprint, result_fingerprint, manifest_json, payload_json FROM quant_results WHERE result_id = ?", resultID).Scan(
		&manifestFingerprint, &resultFingerprint, &manifestJSON, &payloadJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return result.Record{}, ErrResultRecordNotFound
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return result.Record{}, ctxErr
		}
		return result.Record{}, errors.Join(ErrStorageUnavailable, err)
	}
	if err := ctx.Err(); err != nil {
		return result.Record{}, err
	}
	var record result.Record
	decoder := json.NewDecoder(bytes.NewReader(manifestJSON))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record.Manifest); err != nil {
		return result.Record{}, ErrCorruptRecord
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return result.Record{}, ErrCorruptRecord
	}
	if record.Manifest.ResultID != resultID ||
		record.Manifest.ManifestFingerprint != manifestFingerprint ||
		record.Manifest.ResultFingerprint != resultFingerprint {
		return result.Record{}, ErrCorruptRecord
	}
	record.Payload = append(json.RawMessage(nil), payloadJSON...)
	snapshot, err := record.ValidatedSnapshot()
	if err != nil {
		return result.Record{}, errors.Join(ErrCorruptRecord, err)
	}
	return snapshot, nil
}
