# Sensor Wiring and Verification

This guide connects the DS18B20 water probe and the combined AHT20/BMP280 ambient
module to the Raspberry Pi Zero W 1.1. It matches `deploy/pi.example.yaml` and the
existing service. The pin assignments are planned; record the actual board,
probe identity, addresses, and commissioning results before accepting hardware.

## Identify the connections

Shut down the Pi and disconnect its power, including UPS-backed power, before
changing wiring. Some Zero W boards have an unpopulated 40-pin header; fit a
proper header rather than inserting loose wires into the holes.

The numbers below are **physical header pin numbers**. BCM numbers identify GPIO
signals and are different: physical pin 7 is BCM4. Confirm the pin-1 marker and
orientation against the [official Raspberry Pi header diagram](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#gpio).

| Pi physical pin | Signal | DS18B20 connection | AHT20/BMP280 connection |
| --- | --- | --- | --- |
| 1 | 3.3 V | VDD | Module 3.3 V supply input |
| 6 | Ground | GND | GND |
| 7 | BCM4 / 1-Wire | DQ / DATA | None |
| 3 | BCM2 / SDA1 | None | SDA |
| 5 | BCM3 / SCL1 | None | SCL |

Use a suitable distribution point for shared 3.3 V and ground connections. This
wiring uses 3.3 V supplies and logic throughout. Do not connect GPIO data lines
to a 5 V rail. Verify the actual breakout's supply rating and pin labels; a
board's `VIN` label does not by itself establish compatibility with this plan.

## DS18B20 water probe

Use three-wire, externally powered operation: VDD, DQ, and GND. Identify these
from the probe manufacturer's wiring sheet; cable colors vary. A bare TO-92
sensor and a sealed probe need not expose their connections in the same order.

Connect a **4.7 kOhm pull-up resistor between DQ and 3.3 V**, not in series with
the data wire. Check whether an existing adapter already provides that resistor
before adding another. This is not a parasite-power installation. See the
[DS18B20 datasheet](https://www.analog.com/media/en/technical-documentation/data-sheets/ds18b20.pdf).

```text
Pi pin 1 (3.3 V) --------+---------------- DS18B20 VDD
                        |
                      4.7 kOhm
                        |
Pi pin 7 (BCM4) --------+---------------- DS18B20 DQ
Pi pin 6 (GND) -------------------------- DS18B20 GND
```

Place only the probe's manufacturer-rated waterproof section in the aquarium.
Keep connections and the Pi dry, secure the probe in representative mixed water,
and keep it away from direct contact with the chiller outlet or other localized
heat sources. Calibration remains zero until separately validated.

## AHT20/BMP280 ambient module

Connect the module's supply and ground, SDA to physical pin 3, and SCL to physical
pin 5. Both chips share these I2C wires but have different addresses:

| Chip | Measurement used | Address |
| --- | --- | --- |
| AHT20 | Room temperature and relative humidity | `0x38` |
| BMP280 | Room pressure | `0x77` by default; some boards use `0x76` |

Verify any module pull-ups connect to 3.3 V. Do not add extra I2C pull-ups without
checking the Pi and module's existing resistors. Boards with additional `CS` or
`SDO` pins require their own documented I2C/address configuration; this guide
does not assign unknown breakout pins. The service expects a BMP280, not a BME280
or a BMP180. Keep the ambient module ventilated, dry, and away from Pi heat and
condensation above the aquarium.

The [AHT20 wiring reference](https://learn.adafruit.com/adafruit-aht20/python-circuitpython)
illustrates the I2C signals; its breakout is not proof of your module's pin order.
Confirm the actual pressure chip against the
[BMP280 datasheet](https://www.bosch-sensortec.com/media/boschsensortec/downloads/datasheets/bst-bmp280-ds001.pdf).

## Enable and check the interfaces

Perform these steps on the Pi after checking the unpowered wiring:

1. Power the Pi and run `sudo raspi-config`. Under **Interface Options**, enable
   **1-Wire** and **I2C**, then reboot. The official
   [interface configuration guide](https://www.raspberrypi.com/documentation/computers/configuration.html#enable-or-disable-the-one-wire-interface)
   describes the available options. For manual boot configuration, the relevant
   entries are `dtoverlay=w1-gpio,gpiopin=4` and `dtparam=i2c_arm=on` in the active
   `config.txt` (`/boot/firmware/config.txt` on current images). Avoid duplicating
   existing entries or changing an unrelated overlay.
2. With Axocare stopped if already installed, list the detected probe identities
   and inspect the I2C device. Replace the example probe identity below with the
   exact discovered value:

   ```sh
   ls -d /sys/bus/w1/devices/28-*
   cat /sys/bus/w1/devices/28-000000000001/w1_slave
   ls -l /dev/i2c-1
   ```

   The water reading should end its first line with `YES` for a valid CRC and
   include a second-line value such as `t=18750` for 18.750 degrees Celsius.
   CRC failures, power-on readings of 85 degrees Celsius, or missing devices
   require troubleshooting; they are not valid measurements.
3. For addressed I2C checks, install `i2c-tools` if needed. Keep Axocare stopped
   during these manual transactions. Query only the expected devices:

   ```sh
   sudo i2ctransfer -y 1 w1@0x38 0x71 r1
   sudo i2ctransfer -y 1 w1@0x77 0xd0 r1
   ```

   The first command reads AHT20 status; it is not a humidity conversion. The
   second reads the BMP280 chip ID, expected to be `0x58`. Use `0x76` instead of
   `0x77` only if that is the board's actual configured address. A failure at
   `0x38` does not prevent running the water-monitoring service.
4. Confirm the `axocare` account belongs to the `i2c` group and can read the water
   sysfs file and access `/dev/i2c-1`. The supplied systemd unit grants the I2C
   device explicitly. If the bus path changes, update both its `DeviceAllow`
   entry and the YAML configuration.
5. Set the discovered identities in `/etc/axocare/pi.yaml`, keeping the other
   required service and upload settings from the
   [installation guide](pi-module.md):

   ```yaml
   water_id: 28-000000000001  # Replace with your exact probe identity.
   w1_root: /sys/bus/w1/devices
   i2c_bus: /dev/i2c-1
   aht_address: 0x38
   bmp_address: 0x77
   ```

   This snippet is part of the full configuration, not a standalone file.
   `-check-config` validates configuration and credentials; it does not require
   working sensors and does not certify physical wiring.
6. Start the installed service and inspect its local responses:

   ```sh
   sudo systemctl start axocare-pi
   systemctl is-active axocare-pi
   curl --fail http://127.0.0.1:8080/internal/health
   curl --fail http://127.0.0.1:8080/api/v1/current
   ```

   Allow acquisition and clock synchronization to complete before expecting
   fresh values. This service only observes equipment; the chiller's thermostat
   continues to operate independently.

## Humidity sensor failures do not stop the service

A missing or failing AHT20 is a measurement fault, not a fatal startup or runtime
error. Axocare continues water acquisition, Shelly polling, SQLite storage, local
HTTP diagnostics, and outbound telemetry. No setting needs to be changed merely
because the humidity sensor is absent.

| Failure | Recorded behavior |
| --- | --- |
| AHT20 missing, CRC failure, or busy response | Room temperature and humidity are null with error quality; independent valid water/pressure readings remain stored |
| Humidity alone is invalid | The invalid humidity metric does not discard other valid metrics |
| I2C access remains blocked past the acquisition deadline | Ambient metrics become invalid; water and Shelly acquisition continue and outstanding hardware calls remain bounded |
| Sensor starts responding correctly again | Valid readings resume on a subsequent acquisition cycle without restarting the service |

The AHT20 provides both room temperature and humidity, so a chip-level failure
usually affects both. Pressure can continue only while the shared I2C bus and
BMP280 remain usable. An electrical fault holding SDA/SCL low can affect the
entire ambient module; it does not turn a 1-Wire water measurement into an I2C
measurement. Permanently blocked kernel I/O may require hardware/OS recovery;
the application cannot repair a physical short by retrying.

During an ambient failure, `/internal/health` stays reachable with HTTP 200 and
`state=degraded`, rather than exiting the process. The latest failed telemetry
contains null values; a previously valid local display value is explicitly stale.
A sensor failure does not imply `storage_writable=false` when SQLite is healthy.

For commissioning, power down before disconnecting or reconnecting a module.
Start once with the ambient module absent and verify water readings and service
availability. Power down, reconnect it, and verify valid ambient readings return.
Software tests cover repeated faults, blocked reads, and recovery without an
application restart; these are not instructions to hot-plug live GPIO wiring.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| No `28-*` device | 1-Wire enabled, BCM4/physical pin 7, exact probe wiring, supply and pull-up |
| Repeated water CRC errors | Loose/long wires, pull-up, supply stability, moisture at connections |
| `/dev/i2c-1` missing | I2C enabled, correct OS device path, reboot after interface configuration |
| I2C permission denied | `i2c` group membership, device permissions, systemd `DeviceAllow` |
| AHT20 errors but pressure works | Address `0x38`, chip wiring/power, CRC/calibration state; keep water monitoring running |
| Both ambient chips fail | Shared supply/ground/SDA/SCL and module compatibility |
| BMP280 chip ID differs | Actual chip model and address; do not substitute an incompatible sensor driver |
| Old values remain visible | Inspect freshness/status and clock health; last-good values are not new readings |
