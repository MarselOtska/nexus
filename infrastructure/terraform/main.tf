terraform {
  required_version = ">= 1.6"
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "~> 4.0"
    }
  }
}
provider "azurerm" {
  features {}
}
variable "region" { default = "westeurope" }
variable "prefix" {
  type = string
  validation {
    condition     = can(regex("^[a-z][a-z0-9]{5,15}$", var.prefix))
    error_message = "Use 6 to 16 lowercase alphanumeric characters starting with a letter."
  }
}
variable "image" {
  type        = string
  description = "Public registry reference for the simulated operations API, pinned by SHA256."
  validation {
    condition     = can(regex("@sha256:[0-9a-f]{64}$", var.image))
    error_message = "Supply an immutable image digest."
  }
}
variable "database" {
  type        = string
  sensitive   = true
  description = "TLS connection string to a dedicated disposable PostgreSQL simulation database."
}
variable "token" {
  type      = string
  sensitive = true
  validation {
    condition     = length(var.token) >= 32
    error_message = "Use a unique random token with at least 32 characters."
  }
}
resource "azurerm_resource_group" "demo" {
  name     = "${var.prefix}-simulation"
  location = var.region
}
resource "azurerm_storage_account" "archive" {
  name                            = "${var.prefix}archive"
  resource_group_name             = azurerm_resource_group.demo.name
  location                        = var.region
  account_tier                    = "Standard"
  account_replication_type        = "LRS"
  allow_nested_items_to_be_public = false
  min_tls_version                 = "TLS1_2"
}
resource "azurerm_storage_container" "exports" {
  name                  = "synthetic-exports"
  storage_account_id    = azurerm_storage_account.archive.id
  container_access_type = "private"
}
resource "azurerm_container_app_environment" "lab" {
  name                = "${var.prefix}-lab"
  resource_group_name = azurerm_resource_group.demo.name
  location            = var.region
}
resource "azurerm_container_app" "api" {
  name                         = "${var.prefix}-api"
  container_app_environment_id = azurerm_container_app_environment.lab.id
  resource_group_name          = azurerm_resource_group.demo.name
  revision_mode                = "Single"
  secret {
    name  = "database"
    value = var.database
  }
  secret {
    name  = "token"
    value = var.token
  }
  ingress {
    external_enabled = false
    target_port      = 8080
    traffic_weight {
      percentage      = 100
      latest_revision = true
    }
  }
  template {
    min_replicas = 0
    max_replicas = 1
    container {
      name   = "operations"
      image  = var.image
      cpu    = 0.5
      memory = "1Gi"
      env {
        name        = "DATABASE"
        secret_name = "database"
      }
      env {
        name        = "TOKEN"
        secret_name = "token"
      }
    }
  }
}
