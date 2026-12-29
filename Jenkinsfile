pipeline {
	agent any

	options {
		disableConcurrentBuilds()
	}

	stages {
		stage('Checkout'){
			steps {
				checkout scm
			}
		}
		stage('Test') {
			steps {
				sh 'docker run --rm -v "$WORKSPACE":/app -w /app golang:alpine go test -v ./...'
			}
		}
		stage('Prep buildx') {
			steps {
				script {
					env.BUILDX_BUILDER = getBuildxBuilder();
				}
			}
		}
		stage('Verify voice catalog') {
			steps {
				sh '''#!/bin/bash
					set -euo pipefail
					image="gopipertts:verify-$GIT_COMMIT"
					docker buildx build --pull --builder "$BUILDX_BUILDER" \
						--target verification --load -t "$image" .
					trap 'docker image rm "$image"' EXIT
					docker run --rm -v gopipertts-verify:/voices "$image"
				'''
			}
		}
		stage('Build docker Image') {
			steps {
				withCredentials([usernamePassword(credentialsId: 'dockerhub', usernameVariable: 'DOCKERHUB_CREDENTIALS_USR', passwordVariable: 'DOCKERHUB_CREDENTIALS_PSW')]) {
					sh 'docker login -u $DOCKERHUB_CREDENTIALS_USR -p "$DOCKERHUB_CREDENTIALS_PSW"'
				}
				sh """
					docker buildx build \
						--pull \
						--builder \$BUILDX_BUILDER  \
						--build-arg VERIFY_PIPER=1 \
						--platform linux/amd64,linux/arm64,linux/arm/v7 \
						-t nbr23/gopipertts:latest \
						${ "$GIT_BRANCH" == "master" ? "--push" : ""} .
					"""
			}
		}
		stage('Sync github repo') {
			when { branch 'master' }
			steps {
				ghSync()
			}
		}
	}
	post {
		always {
			sh 'docker buildx stop $BUILDX_BUILDER || true'
			sh 'docker buildx rm $BUILDX_BUILDER || true'
		}
	}
}
