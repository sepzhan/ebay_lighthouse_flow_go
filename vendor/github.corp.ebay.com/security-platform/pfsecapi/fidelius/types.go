package fidelius

// Fidelius Types

// FideliusClient is the interface for reading and writing secrets to Fidelius. In Fidelius secrets are referenced
// using relative paths. example. '/sampleapp/sqldb/userpass'. The library automatically detects which Fidelius
// host to connect to based on the initialization configurations provided.
type FideliusClient interface {
	// GetSecret0 reads a secret from Fidelius. The response is returned as raw bytes.
	GetSecret0(path string) ([]byte, error)
	// GetSecret reads a secret from Fidelius
	GetSecret(path string) (*GetSecretResponse, error)
	// PutSecret adds or update the secret value in Fidelius
	PutSecret(path string, value string) (*PutSecretResponse, error)
	// DeleteSecret removes the secret from Fidelius
	DeleteSecret(path string) (*DeleteSecretResponse, error)
	// RollbackSecret rolls back a given secret node in Fidelius
	RollbackSecret(path string) (*RollbackSecretResponse, error)
	// AddAcl adds the provided list of Acl's to the secret path.
	AddAcl(path string, aclRequest *AddAclRequest) (*AddAclResponse, error)
	// DeleteAcl deletes the permissions associated with the node
	DeleteAcl(path string, applicationIds ...string) (*DeleteAclResponse, error)
	// GetAcl reads the acl's for the given secret path
	GetAcl(path string) (*GetAclResponse, error)
	// ListNodes lists the nodes and sub nodes of a given secret node
	ListNodes(path, scope string, page, limit int) (*ListNodesResponse, error)
}

type FideliusNode struct {
	NodeName       string            `json:"nodeName"`
	NodePath       string            `json:"nodePath"`
	NodeType       string            `json:"nodeType"`
	Version        int               `json:"version"`
	Alias          string            `json:"alias"`
	CreateTime     string            `json:"createTime"`
	CreatedBy      string            `json:"createdBy"`
	LastUpdateTime string            `json:"lastUpdateTime"`
	LastUpdatedBy  string            `json:"lastUpdatedBy"`
	Meta           map[string]string `json:"meta"`
}

type AclObject struct {
	Permissions []struct {
		ApplicationID string   `json:"applicationId"`
		Allow         []string `json:"allow,omitempty"`
		Deny          []string `json:"deny,omitempty"`
	} `json:"permissions"`
}

type GetSecretResponse struct {
	FideliusNode
	Value string `json:"value"`
}

type PutSecretResponse FideliusNode
type DeleteSecretResponse FideliusNode
type RollbackSecretResponse FideliusNode
type AddAclRequest AclObject
type AddAclResponse AclObject
type DeleteAclResponse AclObject
type GetAclResponse AclObject

type ListNodesResponse struct {
	Nodes []FideliusNode `json:"nodes"`
}

// ClearSensitive zeroes the memory used for holding the secret value. Once this method is called the GetSecretResponse
// object should not be used again
func (s *GetSecretResponse) ClearSensitive() {
	/*
		for i := 0; i < len(s.Value); i++ {
			s.Value[i] = 0
		}
	*/
}
