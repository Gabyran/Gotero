package cos

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"hash"
)

var padding = []byte{
	0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41, 0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA, 0x01, 0x08,
	0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80, 0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A,
}

type cryptMethod uint8

const (
	cmNone cryptMethod = iota
	cmRC4
	cmAESV2
	cmAESV3
)

type crypt struct {
	v, r      int
	length    int
	o, u      []byte
	oe, ue    []byte
	p         int32
	id        []byte
	encMeta   bool
	stm, str  cryptMethod
	filters   map[Name]cryptMethod
	key       []byte
	ownerAuth bool
}

func newCrypt(ed Dict, id []byte) (*crypt, error) {
	if f, _ := ed["Filter"].(Name); f != "Standard" && f != "" {
		return nil, errors.New("cos: unsupported security handler " + string(f))
	}
	c := &crypt{id: id, encMeta: true, filters: map[Name]cryptMethod{}}
	c.v, _ = AsInt(ed["V"])
	c.r, _ = AsInt(ed["R"])
	c.length = 40
	if l, ok := AsInt(ed["Length"]); ok && l > 0 {
		c.length = l
		if l <= 16 {
			c.length = l * 8
		}
	}
	o, _ := ed["O"].(String)
	u, _ := ed["U"].(String)
	c.o, c.u = []byte(o), []byte(u)
	oe, _ := ed["OE"].(String)
	ue, _ := ed["UE"].(String)
	c.oe, c.ue = []byte(oe), []byte(ue)
	p, _ := AsInt(ed["P"])
	c.p = int32(p)
	if b, ok := ed["EncryptMetadata"].(Bool); ok {
		c.encMeta = bool(b)
	}
	switch c.v {
	case 1, 2, 3:
		c.stm, c.str = cmRC4, cmRC4
		if c.v == 1 {
			c.length = 40
		}
	case 4, 5, 6:
		cf, _ := ed["CF"].(Dict)
		for name, v := range cf {
			fd, _ := v.(Dict)
			m := cmNone
			switch fd["CFM"] {
			case Name("V2"):
				m = cmRC4
			case Name("AESV2"):
				m = cmAESV2
			case Name("AESV3"):
				m = cmAESV3
			}
			if l, ok := AsInt(fd["Length"]); ok && m == cmRC4 && l > 0 {
				if l <= 16 {
					c.length = l * 8
				} else {
					c.length = l
				}
			}
			c.filters[name] = m
		}
		c.filters["Identity"] = cmNone
		get := func(k Name) cryptMethod {
			n, ok := ed[k].(Name)
			if !ok {
				return cmNone
			}
			return c.filters[n]
		}
		c.stm = get("StmF")
		c.str = get("StrF")
		if c.v >= 5 {
			c.length = 256
		}
	default:
		return nil, errors.New("cos: unsupported encryption version")
	}
	if c.length < 40 || c.length > 256 {
		c.length = 128
	}
	return c, nil
}

func (c *crypt) authenticate(pw string) bool {
	if c.r >= 5 {
		return c.auth5([]byte(saslPrep(pw)))
	}
	if c.authUser([]byte(pw)) {
		return true
	}
	return c.authOwner([]byte(pw))
}

func padPassword(pw []byte) []byte {
	out := make([]byte, 32)
	n := copy(out, pw)
	copy(out[n:], padding)
	return out
}

func (c *crypt) computeKey(pw []byte) []byte {
	h := md5.New()
	h.Write(padPassword(pw))
	h.Write(c.o)
	var pb [4]byte
	binary.LittleEndian.PutUint32(pb[:], uint32(c.p))
	h.Write(pb[:])
	h.Write(c.id)
	if c.r >= 4 && !c.encMeta {
		h.Write([]byte{0xff, 0xff, 0xff, 0xff})
	}
	key := h.Sum(nil)
	n := c.length / 8
	if c.r == 2 {
		n = 5
	}
	if n > 16 {
		n = 16
	}
	if c.r >= 3 {
		for i := 0; i < 50; i++ {
			s := md5.Sum(key[:n])
			key = s[:]
		}
	}
	return key[:n]
}

func (c *crypt) userHash(key []byte) []byte {
	if c.r == 2 {
		out := make([]byte, 32)
		ciph, _ := rc4.NewCipher(key)
		ciph.XORKeyStream(out, padding)
		return out
	}
	h := md5.New()
	h.Write(padding)
	h.Write(c.id)
	out := h.Sum(nil)
	tmp := make([]byte, len(key))
	for i := 0; i < 20; i++ {
		for j := range key {
			tmp[j] = key[j] ^ byte(i)
		}
		ciph, _ := rc4.NewCipher(tmp)
		ciph.XORKeyStream(out, out)
	}
	return out
}

func (c *crypt) authUser(pw []byte) bool {
	key := c.computeKey(pw)
	u := c.userHash(key)
	n := 32
	if c.r >= 3 {
		n = 16
	}
	if len(c.u) >= n && bytes.Equal(u[:n], c.u[:n]) {
		c.key = key
		return true
	}
	return false
}

func (c *crypt) authOwner(pw []byte) bool {
	s := md5.Sum(padPassword(pw))
	key := s[:]
	n := c.length / 8
	if c.r == 2 {
		n = 5
	}
	if n > 16 {
		n = 16
	}
	if c.r >= 3 {
		for i := 0; i < 50; i++ {
			s := md5.Sum(key[:n])
			key = s[:]
		}
	}
	key = key[:n]
	user := append([]byte(nil), c.o...)
	if c.r == 2 {
		ciph, _ := rc4.NewCipher(key)
		ciph.XORKeyStream(user, user)
	} else {
		tmp := make([]byte, n)
		for i := 19; i >= 0; i-- {
			for j := range key {
				tmp[j] = key[j] ^ byte(i)
			}
			ciph, _ := rc4.NewCipher(tmp)
			ciph.XORKeyStream(user, user)
		}
	}
	if c.authUser(user) {
		c.ownerAuth = true
		return true
	}
	return false
}

func saslPrep(pw string) string {
	b := []byte(pw)
	if len(b) > 127 {
		b = b[:127]
	}
	return string(b)
}

func (c *crypt) hash5(pw, salt, udata []byte) []byte {
	h := sha256.New()
	h.Write(pw)
	h.Write(salt)
	h.Write(udata)
	k := h.Sum(nil)
	if c.r < 6 {
		return k
	}
	for i := 0; ; i++ {
		var k1 []byte
		for j := 0; j < 64; j++ {
			k1 = append(k1, pw...)
			k1 = append(k1, k...)
			k1 = append(k1, udata...)
		}
		blk, _ := aes.NewCipher(k[:16])
		e := make([]byte, len(k1))
		cipher.NewCBCEncrypter(blk, k[16:32]).CryptBlocks(e, k1)
		sum := 0
		for _, b := range e[:16] {
			sum += int(b)
		}
		var hh hash.Hash
		switch sum % 3 {
		case 0:
			hh = sha256.New()
		case 1:
			hh = sha512.New384()
		default:
			hh = sha512.New()
		}
		hh.Write(e)
		k = hh.Sum(nil)
		if i >= 63 && int(e[len(e)-1]) <= i-31 {
			break
		}
	}
	return k[:32]
}

func (c *crypt) auth5(pw []byte) bool {
	if len(c.u) < 48 || len(c.o) < 48 {
		return false
	}
	if bytes.Equal(c.hash5(pw, c.o[32:40], c.u[:48]), c.o[:32]) {
		k := c.hash5(pw, c.o[40:48], c.u[:48])
		if key := aesNoIV(k, c.oe); key != nil {
			c.key = key
			c.ownerAuth = true
			return true
		}
	}
	if bytes.Equal(c.hash5(pw, c.u[32:40], nil), c.u[:32]) {
		k := c.hash5(pw, c.u[40:48], nil)
		if key := aesNoIV(k, c.ue); key != nil {
			c.key = key
			return true
		}
	}
	return false
}

func aesNoIV(key, data []byte) []byte {
	if len(data) < 32 {
		return nil
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	out := make([]byte, 32)
	cipher.NewCBCDecrypter(blk, make([]byte, 16)).CryptBlocks(out, data[:32])
	return out
}

func (c *crypt) objectKey(r Ref, m cryptMethod) []byte {
	if m == cmAESV3 {
		return c.key
	}
	h := md5.New()
	h.Write(c.key)
	h.Write([]byte{byte(r.Num), byte(r.Num >> 8), byte(r.Num >> 16), byte(r.Gen), byte(r.Gen >> 8)})
	if m == cmAESV2 {
		h.Write([]byte("sAlT"))
	}
	k := h.Sum(nil)
	n := len(c.key) + 5
	if n > 16 {
		n = 16
	}
	return k[:n]
}

func (c *crypt) decryptWith(r Ref, m cryptMethod, data []byte) []byte {
	switch m {
	case cmRC4:
		out := make([]byte, len(data))
		ciph, err := rc4.NewCipher(c.objectKey(r, m))
		if err != nil {
			return data
		}
		ciph.XORKeyStream(out, data)
		return out
	case cmAESV2, cmAESV3:
		return aesDecrypt(c.objectKey(r, m), data)
	}
	return data
}

func aesDecrypt(key, data []byte) []byte {
	if len(data) < 16 {
		return nil
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return data
	}
	iv := data[:16]
	body := data[16:]
	body = body[:len(body)/16*16]
	out := make([]byte, len(body))
	cipher.NewCBCDecrypter(blk, iv).CryptBlocks(out, body)
	if n := len(out); n > 0 {
		p := int(out[n-1])
		if p >= 1 && p <= 16 && p <= n {
			ok := true
			for _, b := range out[n-p:] {
				if int(b) != p {
					ok = false
					break
				}
			}
			if ok {
				out = out[:n-p]
			}
		}
	}
	return out
}

func (c *crypt) decryptString(r Ref, s []byte) []byte {
	return c.decryptWith(r, c.str, s)
}

func (c *crypt) decryptStream(r Ref, s []byte, filter Name) []byte {
	m := c.stm
	if filter != "" {
		if fm, ok := c.filters[filter]; ok {
			m = fm
		}
	}
	return c.decryptWith(r, m, s)
}

func (c *crypt) encryptWith(r Ref, m cryptMethod, data []byte, iv []byte) []byte {
	switch m {
	case cmRC4:
		out := make([]byte, len(data))
		ciph, err := rc4.NewCipher(c.objectKey(r, m))
		if err != nil {
			return data
		}
		ciph.XORKeyStream(out, data)
		return out
	case cmAESV2, cmAESV3:
		blk, err := aes.NewCipher(c.objectKey(r, m))
		if err != nil {
			return data
		}
		p := 16 - len(data)%16
		body := append(append([]byte(nil), data...), bytes.Repeat([]byte{byte(p)}, p)...)
		out := make([]byte, 16+len(body))
		copy(out, iv)
		cipher.NewCBCEncrypter(blk, out[:16]).CryptBlocks(out[16:], body)
		return out
	}
	return data
}
