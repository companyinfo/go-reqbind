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
	"strings"
)

// lowercaseHeaders converts all header keys to lowercase for case-insensitive matching.
func lowercaseHeaders(headers http.Header) http.Header {
	lowercasedHeaders := http.Header{}

	for key, values := range headers {
		lowercasedHeaders[strings.ToLower(key)] = values
	}

	return lowercasedHeaders
}
