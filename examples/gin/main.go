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

// Command gin shows Bind inside a gin handler: the handler passes ctx.Request and ctx.Param, so
// path parameters come from gin's router instead of a URL template. It is a separate module so
// that the go-reqbind library itself does not depend on gin.
package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/gin-gonic/gin"
	"go.companyinfo.dev/go-reqbind"
)

// UpdateDocumentRequest binds a path parameter, a query parameter and a JSON body.
type UpdateDocumentRequest struct {
	PathParams struct {
		DocumentID int64 `goReq:"documentID" validate:"gt=0"`
	} `goReq:"path"`

	QueryParams struct {
		Notify bool `goReq:"notify"`
	} `goReq:"query"`

	Body struct {
		Title string `json:"title" validate:"required,min=3"`
	} `goReq:"body"`
}

func main() {
	gin.SetMode(gin.ReleaseMode)

	// Build the binder once and share it between handlers: it is safe for concurrent use.
	binder, err := reqbind.New(reqbind.Config{MaxBodyBytes: 1 << 20})
	if err != nil {
		log.Fatalf("Error building binder: %v", err)
	}

	router := gin.New()
	router.PUT("/documents/:documentID", func(ctx *gin.Context) {
		request := &UpdateDocumentRequest{}
		violations, err := binder.Bind(ctx.Request, request, &reqbind.BindOptions{PathParam: ctx.Param})
		switch {
		case errors.Is(err, reqbind.ErrEmptyBody),
			errors.Is(err, reqbind.ErrInvalidJSON),
			errors.Is(err, reqbind.ErrBodyTooLarge):
			// The body is unreadable: the client is at fault, but there is nothing to point at.
			ctx.JSON(http.StatusBadRequest, gin.H{"errors": []gin.H{{"detail": err.Error()}}})
		case err != nil:
			// Any other error is a bug on the server side, e.g. the route and the struct disagree.
			ctx.JSON(http.StatusInternalServerError, gin.H{"errors": []gin.H{{"detail": "internal error"}}})
		case len(violations) > 0:
			// A nil error with violations: the client sent something wrong.
			ctx.JSON(http.StatusBadRequest, gin.H{"errors": violations})
		default:
			ctx.JSON(http.StatusOK, gin.H{
				"id":     request.PathParams.DocumentID,
				"title":  request.Body.Title,
				"notify": request.QueryParams.Notify,
			})
		}
	})

	for _, call := range []struct{ target, body string }{
		{"/documents/42?notify=true", `{"title":"Annual report"}`},
		{"/documents/abc", `{"title":"Annual report"}`},
		{"/documents/42", `{"title":"AR"}`},
		{"/documents/42", `{"title":`},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, call.target, strings.NewReader(call.body)))
		fmt.Printf("PUT %s -> %d %s\n", call.target, rec.Code, strings.TrimSpace(rec.Body.String()))
	}
}
