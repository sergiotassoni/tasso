#!/usr/bin/env python3
# Uso: python3 -I versione_syso.py FILE.syso 3.3.2.0 3.3.3.0  (stessa lunghezza)
import struct, sys
p, old, new = sys.argv[1:4]
assert len(old) == len(new)
o = [int(x) for x in old.split('.')]; n = [int(x) for x in new.split('.')]
assert len(o) == 4 and len(n) == 4
b = bytearray(open(p, 'rb').read())
sig = struct.pack('<I', 0xFEEF04BD); i = b.find(sig)
assert i >= 0 and b.find(sig, i + 1) < 0, "VS_FIXEDFILEINFO assente o doppio"
ms_o, ls_o = (o[0] << 16) | o[1], (o[2] << 16) | o[3]
ms_n, ls_n = (n[0] << 16) | n[1], (n[2] << 16) | n[3]
f = list(struct.unpack('<6I', b[i:i+24]))
assert f[2:6] == [ms_o, ls_o, ms_o, ls_o], "numeri diversi da %s" % old
b[i+8:i+24] = struct.pack('<4I', ms_n, ls_n, ms_n, ls_n)
u_o, u_n = old.encode('utf-16le'), new.encode('utf-16le')
assert b.count(u_o) == 2, "attese 2 stringhe UTF-16 (FileVersion, ProductVersion)"
b = b.replace(u_o, u_n)
a_o, a_n = ('version="%s"' % old).encode(), ('version="%s"' % new).encode()
assert b.count(a_o) in (0, 1)          # manifest dentro il .syso (Tasso, Zip, PDF: 1; Setup: 0)
b = b.replace(a_o, a_n)
open(p, 'wb').write(bytes(b)); print(p, old, '->', new)
