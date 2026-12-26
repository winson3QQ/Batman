// USB descriptors: one boot keyboard. VID/PID 1209:0001 is the pid.codes test pair (https://pid.codes/1209/0001/),
// deliberately NOT Raspberry Pi's 2e8a: KB-1 must block the port whatever ID the firmware claims.
#include "tusb.h"

static const tusb_desc_device_t dev = {
    .bLength = sizeof(tusb_desc_device_t), .bDescriptorType = TUSB_DESC_DEVICE, .bcdUSB = 0x0200,
    .bDeviceClass = 0, .bDeviceSubClass = 0, .bDeviceProtocol = 0, .bMaxPacketSize0 = CFG_TUD_ENDPOINT0_SIZE,
    .idVendor = 0x1209, .idProduct = 0x0001, .bcdDevice = 0x0100,
    .iManufacturer = 1, .iProduct = 2, .iSerialNumber = 0, .bNumConfigurations = 1};

uint8_t const *tud_descriptor_device_cb(void) { return (uint8_t const *)&dev; }

static const uint8_t report[] = {TUD_HID_REPORT_DESC_KEYBOARD()};
uint8_t const *tud_hid_descriptor_report_cb(uint8_t itf) { (void)itf; return report; }

#define CFG_LEN (TUD_CONFIG_DESC_LEN + TUD_HID_DESC_LEN)
static const uint8_t cfg[] = {
    TUD_CONFIG_DESCRIPTOR(1, 1, 0, CFG_LEN, 0, 100),
    TUD_HID_DESCRIPTOR(0, 0, HID_ITF_PROTOCOL_KEYBOARD, sizeof(report), 0x81, CFG_TUD_HID_EP_BUFSIZE, 10)};
uint8_t const *tud_descriptor_configuration_cb(uint8_t index) { (void)index; return cfg; }

static const char *strs[] = {"", "Batman bench", "KO-1 test keyboard (types a marker)"};
static uint16_t buf[48];
uint16_t const *tud_descriptor_string_cb(uint8_t index, uint16_t langid) {
    (void)langid;
    uint8_t n = 0;
    if (index == 0) {
        buf[1] = 0x0409;
        n = 1;
    } else {
        if (index >= sizeof(strs) / sizeof(strs[0])) return NULL;
        const char *s = strs[index];
        while (s[n] && n < 47) { buf[1 + n] = (uint8_t)s[n]; n++; }
    }
    buf[0] = (uint16_t)((TUSB_DESC_STRING << 8) | (2 * n + 2));
    return buf;
}
