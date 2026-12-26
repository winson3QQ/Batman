// kbd-typer: 5 s after it is enumerated, and then every 10 s, type "BATMAN-KO1-MARKER" and Enter.
// Bench row KO-1 (#405 B signing host): with the KB-1 udev rule the text must never reach the system.
#include "pico/stdlib.h"
#include "tusb.h"

static const char marker[] = "BATMAN-KO1-MARKER\n";

static uint8_t keycode(char c, uint8_t *mod) {
    *mod = 0;
    if (c >= 'A' && c <= 'Z') { *mod = KEYBOARD_MODIFIER_LEFTSHIFT; return HID_KEY_A + (c - 'A'); }
    if (c >= '0' && c <= '9') return c == '0' ? HID_KEY_0 : HID_KEY_1 + (c - '1');
    if (c == '-') return HID_KEY_MINUS;
    if (c == '\n') return HID_KEY_ENTER;
    return 0;
}

static void send(uint8_t mod, uint8_t key) {
    uint8_t keys[6] = {key, 0, 0, 0, 0, 0};
    while (!tud_hid_ready()) tud_task();
    tud_hid_keyboard_report(0, mod, key ? keys : NULL);
    for (int i = 0; i < 20; i++) { tud_task(); sleep_ms(1); }
}

int main(void) {
    tusb_init();
    absolute_time_t next = 0;
    bool armed = false;
    for (;;) {
        tud_task();
        if (!tud_mounted()) { armed = false; continue; }
        if (!armed) { next = make_timeout_time_ms(5000); armed = true; }
        if (absolute_time_diff_us(get_absolute_time(), next) <= 0) {
            for (const char *p = marker; *p; p++) {
                uint8_t mod, k = keycode(*p, &mod);
                send(mod, k);
                send(0, 0);
            }
            next = make_timeout_time_ms(10000);
        }
    }
}

// required by TinyUSB's HID class; this device has no input from the host
uint16_t tud_hid_get_report_cb(uint8_t itf, uint8_t id, hid_report_type_t t, uint8_t *b, uint16_t n) {
    (void)itf; (void)id; (void)t; (void)b; (void)n;
    return 0;
}
void tud_hid_set_report_cb(uint8_t itf, uint8_t id, hid_report_type_t t, uint8_t const *b, uint16_t n) {
    (void)itf; (void)id; (void)t; (void)b; (void)n;
}
