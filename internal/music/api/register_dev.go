package api

import (
	"context"
	"encoding/json"
	"math/rand"

	"github.com/rinnki-L/mimao/internal/music/client"
)

// RegisteredDevice is the dfid assigned by the device service.
type RegisteredDevice struct{ Dfid string }

// RegisterDeviceFn is the injectable seam used by DeviceBootstrap.
type RegisterDeviceFn func(context.Context, *client.Client, client.Identity) (RegisteredDevice, error)

// deviceProfile matches register_dev.rs DeviceProfile::new declaration order.
// Field order is preserved because the registration envelope encrypts the
// serialized JSON bytes directly.
type deviceProfile struct {
	AvailableRamSize   int64  `json:"availableRamSize"`
	AvailableRomSize   int64  `json:"availableRomSize"`
	AvailableSDSize    int64  `json:"availableSDSize"`
	BasebandVer        string `json:"basebandVer"`
	BatteryLevel       int    `json:"batteryLevel"`
	BatteryStatus      int    `json:"batteryStatus"`
	Brand              string `json:"brand"`
	BuildSerial        string `json:"buildSerial"`
	Device             string `json:"device"`
	Imei               string `json:"imei"`
	Imsi               string `json:"imsi"`
	Manufacturer       string `json:"manufacturer"`
	UUID               string `json:"uuid"`
	Accelerometer      bool   `json:"accelerometer"`
	AccelerometerValue string `json:"accelerometerValue"`
	Gravity            bool   `json:"gravity"`
	GravityValue       string `json:"gravityValue"`
	Gyroscope          bool   `json:"gyroscope"`
	GyroscopeValue     string `json:"gyroscopeValue"`
	Light              bool   `json:"light"`
	LightValue         string `json:"lightValue"`
	Magnetic           bool   `json:"magnetic"`
	MagneticValue      string `json:"magneticValue"`
	Orientation        bool   `json:"orientation"`
	OrientationValue   string `json:"orientationValue"`
	Pressure           bool   `json:"pressure"`
	PressureValue      string `json:"pressureValue"`
	StepCounter        bool   `json:"step_counter"`
	StepCounterValue   string `json:"step_counterValue"`
	Temperature        bool   `json:"temperature"`
	TemperatureValue   string `json:"temperatureValue"`
}

func deviceProfileJSON(guid string) ([]byte, error) {
	return json.Marshal(deviceProfile{
		AvailableRamSize: 4983533568,
		AvailableRomSize: 48114719,
		AvailableSDSize:  48114717,
		BatteryLevel:     100,
		BatteryStatus:    3,
		Brand:            "Redmi",
		BuildSerial:      "unknown",
		Device:           "marble",
		Imei:             guid,
		Manufacturer:     "Xiaomi",
		UUID:             guid,
	})
}

// RegisterDevice upgrades a dfid='-' anonymous identity via
// POST /risk/v3/r_register_dev (registration origin, cloud=false).
// seed and r are injectable for deterministic tests.
func RegisterDevice(
	ctx context.Context,
	c *client.Client,
	identity client.Identity,
	seed string,
	r *rand.Rand,
) (RegisteredDevice, error) {
	if identity.GUID == "" {
		return RegisteredDevice{}, client.NewAPIError(client.KindInput, "设备 GUID 无效")
	}
	anonymous := identity.WithoutAccount()
	plain, err := deviceProfileJSON(anonymous.GUID)
	if err != nil {
		return RegisteredDevice{}, err
	}
	if seed == "" {
		seed = client.RandomRegistrationSeed(r)
	}
	envelope, err := client.NewRegistrationEnvelope(plain, seed, 0, "")
	if err != nil {
		return RegisteredDevice{}, err
	}
	resp, err := c.SendEndpoint(ctx, anonymous, client.Endpoint{
		Origin: client.OriginRegistration,
		Path:   "/risk/v3/r_register_dev",
		Method: "POST",
		Params: map[string]string{
			"part":   "1",
			"platid": "1",
			"p":      envelope.Portrait,
		},
		Body: envelope.Base64Body(),
		Headers: [][2]string{
			{"Content-Type", "application/x-www-form-urlencoded"},
			{"Accept", "application/json, text/plain, */*"},
			{"kg-rc", "1"},
			{"kg-thash", "5d816a0"},
			{"kg-rec", "1"},
			{"kg-rf", "B9EDA08A64250DEFFBCADDEE00F8F25F"},
		},
	}, false, false)
	if err != nil {
		return RegisteredDevice{}, err
	}
	decrypted, err := envelope.DecryptResponse(resp.Bytes)
	if err != nil {
		return RegisteredDevice{}, err
	}
	return convertRegisteredDevice(decrypted)
}

func convertRegisteredDevice(plain []byte) (RegisteredDevice, error) {
	env, err := DecodeEnvelope(plain)
	if err != nil {
		return RegisteredDevice{}, err
	}
	if env.Status != 1 || env.ErrorCode != 0 {
		return RegisteredDevice{}, client.NewAPIErrorWithCode(client.KindBusiness,
			"设备注册失败（status="+itoa(env.Status)+"）", env.ErrorCode)
	}
	if list, ok := env.Data.([]any); ok && len(list) == 0 {
		return RegisteredDevice{}, client.NewAPIError(client.KindDeviceRegistrationUnassigned, "设备服务未返回设备身份")
	}
	data, err := RequiredWireMap(env.Data, "data")
	if err != nil {
		return RegisteredDevice{}, err
	}
	dfidField, ok := data["dfid"]
	if !ok {
		return RegisteredDevice{}, client.NewAPIError(client.KindDeviceRegistrationUnassigned, "设备服务未返回设备身份")
	}
	dfid := WireText(dfidField)
	if dfid == "" || dfid == "-" || len(dfid) > 512 {
		return RegisteredDevice{}, client.NewAPIError(client.KindAuthentication, "服务未返回有效登录凭证")
	}
	return RegisteredDevice{Dfid: dfid}, nil
}
