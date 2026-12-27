# Fidelius Secret Setup

Secrets are stored in Fidelius (sam.muse.vip.ebay.com) and fetched at pod
startup by the Microvault sidecar — no k8s Secrets objects needed.

## Steps in SAM portal (sam.muse.vip.ebay.com)

1. Navigate to **nla → production**
2. **Create a folder** called `lighthouse`
3. Inside `lighthouse/`, create these keys:

| Key name          | Value                          |
|-------------------|--------------------------------|
| mysql_password    | (MySQL DB password)            |
| n8n_password      | (n8n basic-auth password)      |
| slack_bot_token   | xoxb-...                       |
| slack_webhook_url | https://hooks.slack.com/...    |
| meraki_api_key    | (Meraki API key)               |
| mist_api_token    | (Mist API token)               |

The resulting Fidelius paths will be `/nla/lighthouse/<key_name>`.
Both preprod and prod use the same paths (same pattern as nessie, snow, spectron, etc.).

## How it works

1. The pod annotation `microvault.tess.io/enabled: "true"` causes Tess to inject
   the Microvault sidecar alongside the app container.
2. At startup `loadSecrets()` in main.go reads each `*_PATH` env var from the
   ConfigMap and calls `microvault.GetSecret(ctx, path)` (gRPC to localhost:10000).
3. The resolved values are written back via `os.Setenv` so all downstream
   `os.Getenv("MYSQL_PASSWORD")` calls in drivers work without any changes.
