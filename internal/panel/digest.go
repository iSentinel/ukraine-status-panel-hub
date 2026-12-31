package panel

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// digestField finds name=value or name="value" in the login question.
var digestField = regexp.MustCompile(`(\w+)=(?:"([^"]*)"|([^\s,"]+))`)

// digestHeader answers the login question of a panel (HTTP Digest, MD5).
//
// The password itself is never sent, only a sum made with it. MD5 is what
// the firmware uses; the panel has no HTTPS, so there is nothing stronger.
func digestHeader(challenge, method, path, user, password string) (string, error) {
	rest, isDigest := strings.CutPrefix(challenge, "Digest ")
	if !isDigest {
		return "", errors.New("the panel asks for an unknown kind of login")
	}
	fields := map[string]string{}
	for _, match := range digestField.FindAllStringSubmatch(rest, -1) {
		fields[strings.ToLower(match[1])] = match[2] + match[3]
	}
	if fields["nonce"] == "" || fields["qop"] != "auth" {
		return "", errors.New("the panel asks for an unknown kind of login")
	}
	clientNonce := rand.Text()
	const count = "00000001"
	secret := md5Hex(user + ":" + fields["realm"] + ":" + password)
	request := md5Hex(method + ":" + path)
	response := md5Hex(strings.Join([]string{
		secret, fields["nonce"], count, clientNonce, "auth", request}, ":"))
	return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", `+
		`qop=auth, nc=%s, cnonce="%s", response="%s"`,
		user, fields["realm"], fields["nonce"], path, count, clientNonce, response), nil
}

// login adds the answer to the login question to a new request.
func login(request *http.Request, challenge, user, password string) error {
	header, err := digestHeader(challenge, request.Method, request.URL.Path, user, password)
	if err == nil {
		request.Header.Set("Authorization", header)
	}
	return err
}

// md5Hex returns the MD5 sum of a text as lower-case hex digits.
func md5Hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}
