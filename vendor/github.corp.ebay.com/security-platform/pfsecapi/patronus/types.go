package patronus

import (
	"github.corp.ebay.com/security-platform/pfsecapi/util"
)

// Patronus Types

// PatronusClient is the interface for reading and managing Keys from Patronus
type PatronusClient interface {
	//CreateKey creates a new key using the provided key profile
	CreateKey(path string, profile string) (*CreateKeyResponse, error)
	//RotateKey rotates the key to its next version
	RotateKey(path string) (*RotateKeyResponse, error)
	// GetKey reads a key from  Get methods will not return the key material associated with the key. keyRef can be path, id or path with version
	GetKey(keyRef string) (*GetKeyResponse, error)
    // Get all the keys metadata specified by path
	GetKeys(path string) ([]GetKeyResponse, error)
	//ExportKey exports the key from Patronus including the key material. keyRef can be a path, id or path with version number
	ExportKey(keyRef string) (*ExportKeyResponse, error)
	// AddAcl adds the provided acl to the key
	AddAcl(path string, aclRequest *AddAclRequest) (*AddAclResponse, error)
	//GetAcl reads the acl for the key
	GetAcl(path string) (*GetAclResponse, error)
	//GetExpiredKeys returns all the keys that will be expired in the provided window
	GetExpiredKeys(path string, days int) (string, error)
	// ListKeyOwners lists all the applications available in Patronus which owns one are more keys
	ListKeyOwners() (string, error)
}

type PatronusNode struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Application string                 `json:"application"`
	CreatedBy   string                 `json:"createdBy"`
	CreateTime  util.CustomTime        `json:"createTime"`
	UpdatedBy   string                 `json:"updatedBy"`
	UpdateTime  util.CustomTime        `json:"updateTime"`
	Path        string                 `json:"path"`
	Parent      string                 `json:"parent"`
	NodeType    string                 `json:"nodeType"`
	Permissions []Permission           `json:"permissions"`
	SysMeta     map[string]interface{} `json:"sysMeta"`
	UserMeta    map[string]interface{} `json:"userMeta"`
}

type PatronusKey struct {
	PatronusNode
	Version    int             `json:"version"`
	Type       string          `json:"type"`
	Format     string          `json:"format"`
	State      string          `json:"state"`
	Algorithm  string          `json:"algorithm"`
	Digest     string          `json:"digest"`
	Size       int             `json:"size"`
	Mode       string          `json:"mode"`
	Padding    string          `json:"padding"`
	AuthTagLen int             `json:"authTagLen"`
	Exportable bool            `json:"exportable"`
	AutoRotate bool            `json:"autoRotate"`
	Expiry     util.CustomTime `json:"expiry"`
	Usages     []string        `json:"usages"`
	PublicKey  string          `json:"publicKey"`
	Imported   bool            `json:"imported"`
}

type ExportablePatronusKey struct {
	PatronusKey
	Material string `json:"material"`
}

type Permission struct {
	Application string   `json:"application"`
	Allow       []string `json:"allow"`
}

type AddAclRequest struct {
	Permissions []Permission `json:"permissions"`
}

type CreateKeyResponse PatronusKey
type RotateKeyResponse PatronusKey
type GetKeyResponse PatronusKey
type ExportKeyResponse ExportablePatronusKey
type AddAclResponse PatronusNode
type GetAclResponse PatronusNode
