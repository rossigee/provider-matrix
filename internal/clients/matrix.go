/*
Copyright 2025 The Crossplane Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package clients

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	xpv1 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"github.com/pkg/errors"
	"github.com/rossigee/provider-matrix/apis/v1beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/id"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	// DefaultTimeout for Matrix API operations
	defaultTimeout = 30 * time.Second
)

// Client interface for Matrix API operations
type Client interface {
	// User operations
	CreateUser(ctx context.Context, user *UserSpec) (*User, error)
	GetUser(ctx context.Context, userID string) (*User, error)
	UpdateUser(ctx context.Context, userID string, user *UserSpec) (*User, error)
	DeactivateUser(ctx context.Context, userID string) error

	// Room operations
	CreateRoom(ctx context.Context, room *RoomSpec) (*Room, error)
	GetRoom(ctx context.Context, roomID string) (*Room, error)
	UpdateRoom(ctx context.Context, roomID string, room *RoomSpec) (*Room, error)
	DeleteRoom(ctx context.Context, roomID string) error

	// Power level operations
	SetPowerLevels(ctx context.Context, roomID string, powerLevels *PowerLevelSpec) error
	GetPowerLevels(ctx context.Context, roomID string) (*PowerLevelContent, error)

	// Room alias operations
	CreateRoomAlias(ctx context.Context, alias string, roomID string) error
	GetRoomAlias(ctx context.Context, alias string) (*RoomAlias, error)
	DeleteRoomAlias(ctx context.Context, alias string) error

	// Admin operations
	ListUsers(ctx context.Context, from string, limit int) (*ListUsersResponse, error)
	ListRooms(ctx context.Context, from string, limit int) (*ListRoomsResponse, error)
	MakeRoomAdmin(ctx context.Context, roomID, userID string) error
	BlockRoom(ctx context.Context, roomID string, block bool) error
}

// Config holds the configuration for the Matrix client
type Config struct {
	HomeserverURL string
	AdminAPIURL   string
	AccessToken   string
	UserID        string
	DeviceID      string
	ServerType    string
	AdminMode     bool
	HTTPClient    *http.Client
}

// matrixClient implements the Client interface using mautrix-go
type matrixClient struct {
	config      *Config
	client      *mautrix.Client
	adminClient *adminClient
}

// NewClient creates a new Matrix client
func NewClient(config *Config) (Client, error) {
	// Validate homeserver URL
	parsedURL, err := url.Parse(config.HomeserverURL)
	if err != nil {
		return nil, errors.Wrap(err, "invalid homeserver URL")
	}

	// Check that it's a valid HTTP/HTTPS URL
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return nil, errors.New("homeserver URL must use http or https scheme")
	}

	if parsedURL.Host == "" {
		return nil, errors.New("homeserver URL must have a valid host")
	}

	if config.HTTPClient == nil {
		config.HTTPClient = &http.Client{
			Timeout: defaultTimeout,
		}
	}

	// Create mautrix client
	client, err := mautrix.NewClient(config.HomeserverURL, "", "")
	if err != nil {
		return nil, errors.Wrap(err, "failed to create mautrix client")
	}

	client.AccessToken = config.AccessToken
	client.UserID = id.UserID(config.UserID)
	client.DeviceID = id.DeviceID(config.DeviceID)
	client.Client = config.HTTPClient

	// Create admin client if admin mode is enabled
	var adminClient *adminClient
	if config.AdminMode {
		adminClient = newAdminClient(config)
	}

	return &matrixClient{
		config:      config,
		client:      client,
		adminClient: adminClient,
	}, nil
}

// GetConfig extracts the configuration from the provider config
func GetConfig(ctx context.Context, c client.Client, mg resource.Managed) (*Config, error) {
	if _, err := providerConfigKey(mg); err != nil {
		return nil, err
	}
	return UseProviderConfig(ctx, c, mg)
}

// providerConfigKey returns the namespaced name of the ProviderConfig referenced
// by mg. ProviderConfig is namespaced, so the lookup uses the managed resource's
// own namespace. A missing namespace (cluster-scoped callers) looks up cluster-wide.
//
// Namespaced v2 managed resources implement TypedProviderConfigReferencer
// (*ProviderConfigReference), not the legacy ProviderConfigReferencer (*Reference).
func providerConfigKey(mg resource.Managed) (types.NamespacedName, error) {
	var name string
	switch pcr := mg.(type) {
	case resource.TypedProviderConfigReferencer:
		ref := pcr.GetProviderConfigReference()
		if ref == nil || ref.Name == "" {
			return types.NamespacedName{}, errors.New("no providerConfig specified")
		}
		name = ref.Name
	case resource.ProviderConfigReferencer:
		ref := pcr.GetProviderConfigReference()
		if ref == nil || ref.Name == "" {
			return types.NamespacedName{}, errors.New("no providerConfig specified")
		}
		name = ref.Name
	default:
		return types.NamespacedName{}, errors.New("managed resource does not support provider config references")
	}
	ns := ""
	if obj, ok := mg.(client.Object); ok {
		ns = obj.GetNamespace()
	}
	return types.NamespacedName{Name: name, Namespace: ns}, nil
}

// UseProviderConfig extracts configuration from a ProviderConfig
func UseProviderConfig(ctx context.Context, c client.Client, mg resource.Managed) (*Config, error) {
	key, err := providerConfigKey(mg)
	if err != nil {
		return nil, err
	}

	pc := &v1beta1.ProviderConfig{}
	if err := c.Get(ctx, key, pc); err != nil {
		return nil, errors.Wrap(err, "cannot get referenced ProviderConfig")
	}

	t := newProviderConfigUsageTracker(c)
	modernManaged, ok := mg.(resource.ModernManaged)
	if !ok {
		return nil, errors.New("managed resource does not implement ModernManaged")
	}
	if err := t.Track(ctx, modernManaged); err != nil {
		return nil, errors.Wrap(err, "cannot track ProviderConfig usage")
	}

	credBytes, err := resource.CommonCredentialExtractor(ctx, pc.Spec.Credentials.Source, c, pc.Spec.Credentials.CommonCredentialSelectors)
	if err != nil {
		return nil, errors.Wrap(err, "cannot get credentials")
	}

	if len(credBytes) == 0 {
		return nil, errors.New("matrix access token not found in credentials")
	}
	accessToken := string(credBytes)

	adminAPIURL := pc.Spec.HomeserverURL
	if pc.Spec.AdminAPIURL != nil {
		adminAPIURL = *pc.Spec.AdminAPIURL
	}

	serverType := "auto"
	if pc.Spec.ServerType != nil {
		serverType = *pc.Spec.ServerType
	}

	adminMode := false
	if pc.Spec.AdminMode != nil {
		adminMode = *pc.Spec.AdminMode
	}

	userID := ""
	if pc.Spec.UserID != nil {
		userID = *pc.Spec.UserID
	}

	deviceID := ""
	if pc.Spec.DeviceID != nil {
		deviceID = *pc.Spec.DeviceID
	}

	return &Config{
		HomeserverURL: pc.Spec.HomeserverURL,
		AdminAPIURL:   adminAPIURL,
		AccessToken:   accessToken,
		UserID:        userID,
		DeviceID:      deviceID,
		ServerType:    serverType,
		AdminMode:     adminMode,
	}, nil
}

// IsNotFound checks if an error represents a "not found" condition
func IsNotFound(err error) bool {
	if err == nil {
		return false
	}

	// Check for Matrix-specific not found errors
	if mautrixErr, ok := err.(mautrix.HTTPError); ok {
		return mautrixErr.RespError != nil && mautrixErr.RespError.ErrCode == "M_NOT_FOUND"
	}

	// Check for HTTP 404
	if strings.Contains(err.Error(), "404") || strings.Contains(strings.ToLower(err.Error()), "not found") {
		return true
	}

	return false
}

// Admin operations - delegate to adminClient
func (c *matrixClient) ListUsers(ctx context.Context, from string, limit int) (*ListUsersResponse, error) {
	return c.adminClient.listUsers(ctx, from, limit)
}

func (c *matrixClient) ListRooms(ctx context.Context, from string, limit int) (*ListRoomsResponse, error) {
	return c.adminClient.listRooms(ctx, from, limit)
}

func (c *matrixClient) MakeRoomAdmin(ctx context.Context, roomID, userID string) error {
	return c.adminClient.makeRoomAdmin(ctx, roomID, userID)
}

func (c *matrixClient) BlockRoom(ctx context.Context, roomID string, block bool) error {
	return c.adminClient.blockRoom(ctx, roomID, block)
}

// Helper method to validate Matrix IDs
func validateMatrixID(matrixID, idType string) error {
	switch idType {
	case "user":
		if !strings.HasPrefix(matrixID, "@") {
			return fmt.Errorf("user ID must start with @")
		}
	case "room":
		if !strings.HasPrefix(matrixID, "!") {
			return fmt.Errorf("room ID must start with exclamation mark")
		}
	case "alias":
		if !strings.HasPrefix(matrixID, "#") {
			return fmt.Errorf("room alias must start with #")
		}
	}

	parts := strings.Split(matrixID[1:], ":")
	if len(parts) != 2 {
		return fmt.Errorf("invalid Matrix ID format: %s", matrixID)
	}

	return nil
}

// Helper method to extract domain from Matrix ID
func extractDomain(matrixID string) string {
	parts := strings.Split(matrixID, ":")
	if len(parts) == 2 {
		return parts[1]
	}
	return ""
}

// providerConfigUsageTracker is a custom tracker that ensures ProviderConfigUsage
// resources are created in the correct namespace and works with fake clients in tests.
type providerConfigUsageTracker struct {
	kube client.Client
}

// NewProviderConfigUsageTracker creates a new provider config usage tracker
func NewProviderConfigUsageTracker(kube client.Client) resource.ModernTracker {
	return &providerConfigUsageTracker{kube: kube}
}

func newProviderConfigUsageTracker(kube client.Client) resource.ModernTracker {
	return &providerConfigUsageTracker{kube: kube}
}

func (t *providerConfigUsageTracker) Track(ctx context.Context, mg resource.ModernManaged) error {
	// Create ProviderConfigUsage - namespaced resource per CRD definition
	pcu := &v1beta1.ProviderConfigUsage{}
	pcu.SetName(string(mg.GetUID()))
	namespace := mg.GetNamespace()
	if namespace == "" {
		namespace = "crossplane-system"
	}
	pcu.SetNamespace(namespace)
	pcu.SetOwnerReferences([]metav1.OwnerReference{meta.AsOwner(meta.TypedReferenceTo(mg, mg.GetObjectKind().GroupVersionKind()))})

	pcRef := mg.GetProviderConfigReference()
	if pcRef != nil {
		pcu.ProviderConfigReference = xpv1.ProviderConfigReference{
			Kind: "ProviderConfig",
			Name: pcRef.Name,
		}
	}

	resRef := meta.TypedReferenceTo(mg, mg.GetObjectKind().GroupVersionKind())
	if resRef != nil {
		pcu.ResourceReference = *resRef
	}

	err := t.kube.Create(ctx, pcu)
	if err != nil && client.IgnoreAlreadyExists(err) != nil {
		return err
	}
	return nil
}
