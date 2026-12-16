// Copyright © 2026 The Tekton Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package artifacts

import (
	"encoding/base64"
	"testing"

	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
)

func TestFetchManifestDetails_NilForNonOCI(t *testing.T) {
	inline := base64.StdEncoding.EncodeToString([]byte("test data"))
	for _, val := range []pipelinev1.ArtifactValue{
		{Inline: inline},
		{Ref: &pipelinev1.ArtifactStorageRef{Backend: "inline"}},
		{},
	} {
		details, err := FetchManifestDetails(val, nil)
		if err != nil {
			t.Fatalf("FetchManifestDetails() error = %v", err)
		}
		if details != nil {
			t.Errorf("expected nil details, got %+v", details)
		}
	}
}
