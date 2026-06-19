package main

import (
	"appbuilder-grader/grader"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"cloud.google.com/go/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
)

type GCSHandler struct {
	GCSBucket   string
	PublisherId string
	Client	 *s3.Client
}

// NewGCSHandler creates a new GCSHandler with the specified bucket and publisher ID.
func NewGCSHandler(bucket, publisherId string, client *s3.Client) *GCSHandler {
	return &GCSHandler{
		GCSBucket:   bucket,
		PublisherId: publisherId,
		Client: client,
	}
}

// Fetch secrets
func (h *GCSHandler) FetchGCSSecrets(ctx context.Context) {
	// Path is "s3://{secrets bucket}/jenkins/publish/google_play_store/{publisherId}/playstore_api.json"
	// Fetch secrets file from s3 and save to /tmp/playstore_api.json
	if h.Client == nil || h.GCSBucket == "" || h.PublisherId == "" {
		fmt.Printf("GCS access not provided or not configured properly, skipping GCS secrets fetch\n")
		return
	}

	// Implement the logic to fetch the secrets file from S3 and save it to /tmp/playstore_api.json
	// You can use h.Client to interact with S3 and h.GCSBucket and h.PublisherId to construct the S3 key
	result, err := h.Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: &h.GCSBucket,
		Key:    aws.String("jenkins/publish/google_play_store/" + h.PublisherId + "/playstore_api.json"),
	})
	if err != nil {
		log.Printf("Error fetching GCS secrets: %v", err)
		return
	}
	// Process the fetched result
	defer result.Body.Close()
	file, err := os.Create("/tmp/playstore_api.json")
	if err != nil {
		log.Printf("Error creating file: %v", err)
		return
	}
	defer file.Close()
	_, err = io.Copy(file, result.Body)
	if err != nil {
		log.Printf("Error copying file: %v", err)
		return
	}
}

// Fetch analytics
func (h *GCSHandler) FetchAnalytics(ctx context.Context, developerBucketId string, packageName string) {
	// Download GCS analytics from "gs://[developer_bucket_id]/stats/installs/installs_[package_name]_yyyyMM_[dimension].csv"
	if h.Client == nil || developerBucketId == "" {
		return
	}

	// Check developerBucketId is of the form "pubsite_prod_rev_\d+"
	if !strings.HasPrefix(developerBucketId, "pubsite_prod_rev_") {
		log.Printf("Invalid developer bucket ID: %s", developerBucketId)
		return
	}

	// Download stats/installs/installs_[package_name]_yyyyMM_* to /tmp/analytics/
	// (download most recent month's files based on yyyyMM in the filename)
	prefix := "stats/installs/installs_" + packageName + "_"
	// gcs not s3
	storageClient, err := storage.NewClient(ctx, option.WithAuthCredentialsFile(option.ServiceAccount, "/tmp/playstore_api.json"))
	if err != nil {
		log.Printf("Error creating storage client: %v", err)
		return
	}
	defer storageClient.Close()
	allObjects := storageClient.Bucket(developerBucketId).Objects(ctx, &storage.Query{Prefix: prefix})
	// Find most recent yyyyMM
	var mostRecentObject *storage.ObjectAttrs
	for {
		objAttrs, err := allObjects.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			log.Printf("Error iterating GCS objects: %v", err)
			return
		}
		if mostRecentObject == nil || objAttrs.Name > mostRecentObject.Name {
			mostRecentObject = objAttrs
		}
	}
	if mostRecentObject == nil {
		log.Printf("No analytics files found for package: %s", packageName)
		return
	}
	// Download the most recent objects to /tmp/analytics/
	analyticsDir := "/tmp/analytics/"
	if err := os.MkdirAll(analyticsDir, 0755); err != nil {
		log.Printf("Error creating analytics directory: %v", err)
		return
	}
	prefix = mostRecentObject.Name[:strings.LastIndex(mostRecentObject.Name, "_")+1]
	latestMonth := storageClient.Bucket(developerBucketId).Objects(ctx, &storage.Query{Prefix: prefix})
	for {
		objAttrs, err := latestMonth.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			log.Printf("Error iterating GCS objects: %v", err)
			return
		}
		rc, err := storageClient.Bucket(developerBucketId).Object(objAttrs.Name).NewReader(ctx)
		if err != nil {
			log.Printf("Error creating reader for object %s: %v", objAttrs.Name, err)
			continue
		}
		defer rc.Close()
		localFilePath := analyticsDir + objAttrs.Name[strings.LastIndex(objAttrs.Name, "/")+1:]
		file, err := os.Create(localFilePath)
		if err != nil {
			log.Printf("Error creating local file %s: %v", localFilePath, err)
			continue
		}
		defer file.Close()
		if _, err := io.Copy(file, rc); err != nil {
			log.Printf("Error copying data to local file %s: %v", localFilePath, err)
			continue
		}
		log.Printf("Downloaded analytics file: %s", localFilePath)
	}
	grader.HasGCSAccess = true;
}