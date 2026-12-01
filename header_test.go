// Copyright 2026 Company.info B.V.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package reqbind

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBind_UntaggedHeaderFieldBindsByGoName(t *testing.T) {
	ass := assert.New(t)
	type request struct {
		Header struct {
			Accept  []string
			Skipped string `goReq:"-"`
		} `goReq:"header"`
	}
	target := &request{}
	b, err := New(Config{})
	ass.NoError(err)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Add("accept", "text/html")
	r.Header.Add("Accept", "application/json")
	r.Header.Set("Skipped", "x")

	ve, err := b.Bind(r, target, nil)

	ass.NoError(err)
	ass.Empty(ve)
	ass.Equal([]string{"text/html", "application/json"}, target.Header.Accept)
	ass.Empty(target.Header.Skipped)
}
