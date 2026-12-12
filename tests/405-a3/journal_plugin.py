# nbdkit python plugin: a plain file backend that, while a flag file exists, appends every write
# and every flush to a journal. Used by the #405 A3 replay (design 405-signed-boot-design-v3.md §2.2).
# Journal record: 1 byte type ('W' or 'F'), then for W: 8-byte offset, 4-byte length, data.
import builtins, os, struct
import nbdkit

API_VERSION = 2
cfg = {}


def config(key, value):
    cfg[key] = value


def config_complete():
    for k in ('file', 'journal', 'flag'):
        if k not in cfg:
            raise RuntimeError('missing ' + k)


def open(readonly):
    return {'fd': os.open(cfg['file'], os.O_RDWR)}


def get_size(h):
    return os.fstat(h['fd']).st_size


def can_flush(h):
    return True


def can_fua(h):
    return nbdkit.FUA_NATIVE


def recording():
    return os.path.exists(cfg['flag'])


def log(rec):
    # the plugin's own open() above shadows the builtin
    with builtins.open(cfg['journal'], 'ab') as f:
        f.write(rec)


def pread(h, buf, offset, flags):
    data = os.pread(h['fd'], len(buf), offset)
    buf[:len(data)] = data


def pwrite(h, buf, offset, flags):
    data = bytes(buf)
    if recording():
        log(b'W' + struct.pack('<QI', offset, len(data)) + data)
    os.pwrite(h['fd'], data, offset)
    if flags & nbdkit.FLAG_FUA:
        os.fsync(h['fd'])
        if recording():
            log(b'F')


def flush(h, flags):
    os.fsync(h['fd'])
    if recording():
        log(b'F')


def close(h):
    os.close(h['fd'])
