package microvault

import (
	"errors"
	"fmt"
	"github.corp.ebay.com/security-platform/pfsecapi/patronus"
	"github.corp.ebay.com/security-platform/pfsecapi/trustfabric"
)

func unmarshalEnum(enumMap map[string]int32, data []byte, enumVar *int32) bool {
	if len(data) > 1 {
		dataStr := string(data[1 : len(data)-1])
		if val, ok := enumMap[dataStr]; ok {
			*enumVar = val
			return true
		}
	}
	return false
}

func (x *KeyType) UnmarshalJSON(data []byte) (err error) {
	if ok := unmarshalEnum(KeyType_value, data, (*int32)(x)); !ok {
		err = errors.New("Invalid KeyType " + string(data))
	}
	return err
}

func (x *KeyFormat) UnmarshalJSON(data []byte) (err error) {
	if ok := unmarshalEnum(KeyFormat_value, data, (*int32)(x)); !ok {
		err = errors.New("Invalid KeyFormat " + string(data))
	}
	return err
}

func (x *KeyState) UnmarshalJSON(data []byte) (err error) {
	if ok := unmarshalEnum(KeyState_value, data, (*int32)(x)); !ok {
		err = errors.New("Invalid KeyState " + string(data))
	}
	return err
}

func (x *KeyUsage) UnmarshalJSON(data []byte) (err error) {
	if ok := unmarshalEnum(KeyUsage_value, data, (*int32)(x)); !ok {
		err = errors.New("Invalid KeyUsage " + string(data))
	}
	return err
}

func (x *KmsKey) CopyFromExportResponse(r *patronus.ExportKeyResponse) {
	x.CopyFromGetResponse((*patronus.GetKeyResponse)(&r.PatronusKey))
	x.Material = r.Material
}

func (x *KmsKey) CopyFromGetResponse(r *patronus.GetKeyResponse) {
	x.Path = r.Path
	x.Id = r.ID
	x.Name = r.Name
	x.Size = int32(r.Size)
	if state, ok := KeyState_value[r.State]; ok {
		x.State = KeyState(state)
	}
	if keyType, ok := KeyType_value[r.Type]; ok {
		x.Type = KeyType(keyType)
	}
	if format, ok := KeyFormat_value[r.Format]; ok {
		x.Format = KeyFormat(format)
	}
	x.Expiry = r.Expiry.String()
	x.Application = r.Application
	x.Padding = r.Padding
	x.AuthTagLen = int32(r.AuthTagLen)
	x.Mode = r.Mode
	x.Algorithm = r.Algorithm
	x.Version = int32(r.Version)
	x.AutoRotate = r.AutoRotate
	x.CreatedBy = r.CreatedBy
	x.CreateTime = r.CreateTime.String()
	x.Digest = r.Digest
	x.Exportable = r.Exportable
	x.Imported = r.Imported
	x.PublicKey = r.PublicKey
	x.UpdatedBy = r.UpdatedBy
	x.UpdateTime = r.UpdateTime.String()
	for _, usages := range r.Usages {
		if usage, ok := KeyUsage_value[usages]; ok {
			x.Usages = append(x.Usages, KeyUsage(usage))
		}
	}
	if r.SysMeta != nil && len(r.SysMeta) > 0 {
		x.SysMeta = make(map[string]string)
		for key, v := range r.SysMeta {
			x.SysMeta[key] = fmt.Sprintf("%v", v)
		}
	}
	if r.UserMeta != nil && len(r.UserMeta) > 0 {
		x.UserMeta = make(map[string]string)
		for key, v := range r.UserMeta {
			x.UserMeta[key] = fmt.Sprintf("%v", v)
		}
	}
}

func (x *ServicePrincipal) CopyFrom(sp *trustfabric.ServicePrincipal) {
	if sp != nil {
		x.Name = sp.Name
		x.Realm = sp.Realm
		x.Claims = sp.RawClaims
	}
}

func (x *SessionPrincipal) CopyFrom(sp *trustfabric.SessionPrincipal) {
	if sp != nil {
		x.Name = sp.Name
		x.Claims = sp.RawClaims
	}
}
