package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestTheDesignPageShowsTheGalleryInBothColourSchemes(t *testing.T) {
	client := tests.New(t)

	client.Get("/design").AssertOK().AssertInertia("Design/Index")
	client.Get("/design/gallery").AssertOK().AssertInertia("Design/Show")
}

func TestTheDesignPageDoesNotExistInProduction(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_URL": "http://example.com"}))

	client.Get("/design").AssertNotFound()
	client.Get("/design/gallery").AssertNotFound()
}
