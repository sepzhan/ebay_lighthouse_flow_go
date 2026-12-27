package config

// ZTO maintenance device types (from Python const.py).
// Used by the cron to decide which event type to fire.
const (
	DeviceTypeMX           = "MX"
	DeviceTypeAP           = "AP"
	DeviceTypeSwitchWithAP = "Switch (with AP)"
	DeviceTypeWholeNetwork = "Whole Network"
)

// Event type names consumed by CreateOrAggregateEvent.
const (
	EventTypeCertRenew          = "cert_renew"
	EventTypeZtoMaintenanceMist  = "zto_maintenance_mist"
	EventTypeZtoMaintenanceMeraki = "zto_maintenance_meraki"
)
