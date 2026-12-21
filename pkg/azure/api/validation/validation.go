/*
SPDX-FileCopyrightText: Contributors to the Gardener project

SPDX-License-Identifier: Apache-2.0
*/

// Package validation - validation is used to validate cloud specific ProviderSpec
package validation

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/compute/armcompute/v5"
	"github.com/gardener/machine-controller-manager/pkg/apis/machine/v1alpha1"
	"github.com/gardener/machine-controller-manager/pkg/util/provider/machinecodes/codes"
	"github.com/gardener/machine-controller-manager/pkg/util/provider/machinecodes/status"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/gardener/machine-controller-manager-provider-azure/pkg/azure/api"
	"github.com/gardener/machine-controller-manager-provider-azure/pkg/azure/utils"
)

const providerAzure = "Azure"

// ValidateMachineClassProvider checks if the Provider in MachineClass is Azure.
// If it is not then it will return an error indicating that this provider implementation cannot fulfill the request.
func ValidateMachineClassProvider(mcc *v1alpha1.MachineClass) error {
	if mcc.Provider != providerAzure {
		err := field.Invalid(field.NewPath("provider"), mcc.Provider, fmt.Sprintf("Request for provider %s cannot be fulfilled. Only %s provider is supported.", mcc.Provider, providerAzure))
		return status.Error(codes.InvalidArgument, fmt.Sprintf("error validating provider %v", err))
	}
	return nil
}

// ValidateProviderSpec validates the api.AzureProviderSpec.
func ValidateProviderSpec(spec api.AzureProviderSpec) field.ErrorList {
	var allErrs field.ErrorList
	specPath := field.NewPath("providerSpec")

	if utils.IsEmptyString(spec.Location) {
		allErrs = append(allErrs, field.Required(specPath.Child("location"), "must provide a location"))
	} else if !isPrintableASCII(spec.Location) {
		allErrs = append(allErrs, field.Invalid(specPath.Child("location"), spec.Location, "must contain only printable characters"))
	}
	if utils.IsEmptyString(spec.ResourceGroup) {
		allErrs = append(allErrs, field.Required(specPath.Child("resourceGroup"), "must provide a resourceGroup"))
	} else if !isPrintableASCII(spec.ResourceGroup) {
		allErrs = append(allErrs, field.Invalid(specPath.Child("resourceGroup"), spec.ResourceGroup, "must contain only printable characters"))
	}

	allErrs = append(allErrs, validateSubnetInfo(spec.SubnetInfo, specPath.Child("subnetInfo"))...)
	allErrs = append(allErrs, validateProperties(spec.Properties, specPath.Child("properties"))...)
	allErrs = append(allErrs, validateTags(spec.Tags, specPath.Child("tags"))...)
	allErrs = append(allErrs, validateCloudConfiguration(spec.CloudConfiguration, specPath.Child("cloudConfiguration"))...)

	return allErrs
}

// ValidateProviderSecret validates the secret containing the config to create Azure API clients.
func ValidateProviderSecret(secret *corev1.Secret) field.ErrorList {
	var allErrs field.ErrorList
	secretDataPath := field.NewPath("data")
	if utils.IsEmptyString(string(secret.Data[api.ClientID])) && utils.IsEmptyString(string(secret.Data[api.AzureClientID])) && utils.IsEmptyString(string(secret.Data[api.AzureAlternativeClientID])) {
		allErrs = append(allErrs, field.Required(secretDataPath.Child("clientID"), "must provide clientID"))
	}

	var (
		emptyClientSecret = utils.IsEmptyString(string(secret.Data[api.ClientSecret])) &&
			utils.IsEmptyString(string(secret.Data[api.AzureClientSecret])) &&
			utils.IsEmptyString(string(secret.Data[api.AzureAlternativeClientSecret]))
		emptyWorkloadIdentityTokenFile = utils.IsEmptyString(string(secret.Data[api.WorkloadIdentityTokenFile]))
	)

	if !emptyClientSecret && !emptyWorkloadIdentityTokenFile {
		allErrs = append(allErrs, field.Required(secretDataPath.Child("clientSecret"), "clientSecret is mutually exclusive with workloadIdentityTokenFile"))
	} else if emptyClientSecret && emptyWorkloadIdentityTokenFile {
		allErrs = append(allErrs, field.Required(secretDataPath.Child("clientSecret"), "must provide clientSecret or workloadIdentityTokenFile"))
	}

	if utils.IsEmptyString(string(secret.Data[api.SubscriptionID])) && utils.IsEmptyString(string(secret.Data[api.AzureSubscriptionID])) && utils.IsEmptyString(string(secret.Data[api.AzureAlternativeSubscriptionID])) {
		allErrs = append(allErrs, field.Required(secretDataPath.Child("subscriptionID"), "must provide subscriptionID"))
	}

	if utils.IsEmptyString(string(secret.Data[api.TenantID])) && utils.IsEmptyString(string(secret.Data[api.AzureTenantID])) && utils.IsEmptyString(string(secret.Data[api.AzureAlternativeTenantID])) {
		allErrs = append(allErrs, field.Required(secretDataPath.Child("tenantID"), "must provide tenantID"))
	}

	if utils.IsEmptyString(string(secret.Data[api.UserData])) {
		allErrs = append(allErrs, field.Required(secretDataPath.Child("userData"), "must provide userData"))
	}

	return allErrs
}

// ValidateMachineSetConfig validates the now deprecated api.AzureMachineSetConfig. This method should be removed once all
// consumers have migrated away from using this field and moved completely to either api.AzureVirtualMachineProperties.AvailabilitySet
// or AzureVirtualMachineProperties.VirtualMachineScaleSet
func ValidateMachineSetConfig(machineSetConfig *api.AzureMachineSetConfig) field.ErrorList {
	var allErrs field.ErrorList
	fldPath := field.NewPath("providerSpec.properties.machineSet")
	allowedKinds := sets.New(api.MachineSetKindAvailabilitySet, api.MachineSetKindVMO)
	if machineSetConfig != nil && !allowedKinds.Has(machineSetConfig.Kind) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("kind"), machineSetConfig.Kind, fmt.Sprintf("must provide one of %v", allowedKinds)))
	}
	return allErrs
}

func validateSubnetInfo(subnetInfo api.AzureSubnetInfo, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if utils.IsEmptyString(subnetInfo.VnetName) {
		allErrs = append(allErrs, field.Required(fldPath.Child("vnetName"), "must provide vnetName"))
	} else if !isPrintableASCII(subnetInfo.VnetName) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("vnetName"), subnetInfo.VnetName, "must contain only printable characters"))
	}
	if utils.IsEmptyString(subnetInfo.SubnetName) {
		allErrs = append(allErrs, field.Required(fldPath.Child("subnetName"), "must provide subnetName"))
	} else if !isPrintableASCII(subnetInfo.SubnetName) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("subnetName"), subnetInfo.SubnetName, "must contain only printable characters"))
	}
	if subnetInfo.VnetResourceGroup != nil && !isPrintableASCII(*subnetInfo.VnetResourceGroup) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("vnetResourceGroup"), *subnetInfo.VnetResourceGroup, "must contain only printable characters"))
	}

	return allErrs
}

func validateProperties(properties api.AzureVirtualMachineProperties, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	// validate HardwareProfile
	allErrs = append(allErrs, validateHardwareProfile(properties.HardwareProfile, fldPath.Child("hardwareProfile"))...)
	// validate StorageProfile
	allErrs = append(allErrs, validateStorageProfile(properties.StorageProfile, fldPath.Child("storageProfile"))...)
	// validate OSProfile
	allErrs = append(allErrs, validateOSProfile(properties.OsProfile, fldPath.Child("osProfile"))...)
	// validate availability set and vmss
	allErrs = append(allErrs, validateAvailabilityAndScalingConfig(properties, fldPath)...)
	allErrs = append(allErrs, validateCapacityReservationConfig(properties.CapacityReservation, fldPath.Child("capacityReservation"))...)
	allErrs = append(allErrs, validateSecurityProfile(properties.SecurityProfile, fldPath.Child("securityProfile"))...)
	allErrs = append(allErrs, validateIdentityID(properties.IdentityID, fldPath.Child("identityID"))...)
	return allErrs
}

func validateCloudConfiguration(cloudConfiguration *api.CloudConfiguration, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if cloudConfiguration == nil {
		return allErrs
	}

	knownCloudInstances := []string{api.CloudNamePublic, api.CloudNameChina, api.CloudNameGov}

	if cloudName := cloudConfiguration.Name; !slices.Contains(knownCloudInstances, cloudName) {
		allErrs = append(allErrs, field.NotSupported(fldPath.Child("name"), cloudName, knownCloudInstances))
	}

	return allErrs
}

func validateSecurityProfile(securityProfile *api.AzureSecurityProfile, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	if securityProfile == nil {
		return allErrs
	}

	if st := securityProfile.SecurityType; !utils.IsNilOrEmptyStringPtr(st) {
		validValues := stringTypesToString(armcompute.PossibleSecurityTypesValues())
		if ok := isValidEnumString(*st, validValues); !ok {
			allErrs = append(allErrs, field.NotSupported(fldPath.Child("securityType"), st, validValues))
		}
	}

	return allErrs
}

func validateHardwareProfile(hwProfile api.AzureHardwareProfile, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	if utils.IsEmptyString(hwProfile.VMSize) {
		allErrs = append(allErrs, field.Required(fldPath.Child("vmSize"), "must provide vmSize"))
	} else if !isPrintableASCII(hwProfile.VMSize) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("vmSize"), hwProfile.VMSize, "must contain only printable characters"))
	}
	return allErrs
}

func validateStorageProfile(storageProfile api.AzureStorageProfile, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	allErrs = append(allErrs, validateStorageImageRef(storageProfile.ImageReference, fldPath.Child("imageReference"))...)
	allErrs = append(allErrs, validateDiskControllerType(storageProfile.DiskControllerType, fldPath.Child("diskControllerType"))...)
	allErrs = append(allErrs, validateOSDisk(storageProfile.OsDisk, fldPath.Child("osDisk"))...)
	allErrs = append(allErrs, validateDataDisks(storageProfile.DataDisks, fldPath.Child("dataDisks"))...)
	return allErrs
}

func validateDiskControllerType(diskControllerType string, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if utils.IsEmptyString(diskControllerType) {
		return allErrs
	}

	validValues := stringTypesToString(armcompute.PossibleDiskControllerTypesValues())
	if ok := isValidEnumString(diskControllerType, validValues); !ok {
		allErrs = append(allErrs, field.NotSupported(fldPath, diskControllerType, validValues))
	}

	return allErrs
}

func validateOSProfile(osProfile api.AzureOSProfile, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	if utils.IsEmptyString(osProfile.AdminUsername) {
		allErrs = append(allErrs, field.Required(fldPath.Child("adminUsername"), "adminUsername must be provided"))
	} else if !isPrintableASCII(osProfile.AdminUsername) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("adminUsername"), osProfile.AdminUsername, "must contain only printable characters"))
	}
	return allErrs
}

func validateStorageImageRef(imageRef api.AzureImageReference, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	urnIsSet := !utils.IsNilOrEmptyStringPtr(imageRef.URN)
	communityGalleryImageIDIsSet := !utils.IsNilOrEmptyStringPtr(imageRef.CommunityGalleryImageID)
	idIsSet := !utils.IsEmptyString(imageRef.ID)
	sharedGalleryImageIDIsSet := !utils.IsNilOrEmptyStringPtr(imageRef.SharedGalleryImageID)

	exactlyOneIdentifierSet := exactlyOneShouldBeTrue(urnIsSet, communityGalleryImageIDIsSet, idIsSet, sharedGalleryImageIDIsSet)
	if !exactlyOneIdentifierSet {
		return append(allErrs, field.Forbidden(fldPath.Child("id|.urn|.communityGalleryImageID|.sharedGalleryImageID"), "must specify only one of image id, community gallery image id, shared gallery image id or an urn"))
	}

	if urnIsSet {
		allErrs = append(allErrs, validateURN(*imageRef.URN, fldPath.Child("urn"))...)
		return allErrs
	}
	if idIsSet && !isPrintableASCII(imageRef.ID) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("id"), imageRef.ID, "must contain only printable characters"))
	}
	if communityGalleryImageIDIsSet && !isPrintableASCII(*imageRef.CommunityGalleryImageID) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("communityGalleryImageID"), *imageRef.CommunityGalleryImageID, "must contain only printable characters"))
	}
	if sharedGalleryImageIDIsSet && !isPrintableASCII(*imageRef.SharedGalleryImageID) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("sharedGalleryImageID"), *imageRef.SharedGalleryImageID, "must contain only printable characters"))
	}

	return allErrs
}

func validateOSDisk(osDisk api.AzureOSDisk, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	if utils.IsEmptyString(osDisk.CreateOption) {
		allErrs = append(allErrs, field.Required(fldPath.Child("createOption"), "must provide createOption"))
	}
	if osDisk.DiskSizeGB <= 0 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("diskSizeGB"), osDisk.DiskSizeGB, "OSDisk size must be positive and greater than 0"))
	}

	if securityProfile := osDisk.ManagedDisk.SecurityProfile; securityProfile != nil {
		if encryptionType := securityProfile.SecurityEncryptionType; !utils.IsNilOrEmptyStringPtr(encryptionType) {
			validValues := stringTypesToString(armcompute.PossibleSecurityEncryptionTypesValues())
			if ok := isValidEnumString(*encryptionType, validValues); !ok {
				allErrs = append(allErrs, field.NotSupported(fldPath.Child("securityEncryptionType"), encryptionType, validValues))
			}
		}
	}

	return allErrs
}

func validateDataDisks(disks []api.AzureDataDisk, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	if disks == nil {
		return allErrs
	}

	luns := make(map[int32]int, len(disks))
	for _, disk := range disks {
		// Lun should always start from 0 and it cannot be negative. The max value of lun will depend upon the VM type to which the disks are associated.
		// Therefore, we will avoid any max limit check for lun and delegate that responsibility to the provider as that mapping could change over time.
		if disk.Lun < 0 {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("lun"), disk.Lun, "lun must be a positive number"))
		} else {
			luns[disk.Lun]++
		}

		if disk.DiskSizeGB <= 0 {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("diskSizeGB"), disk.DiskSizeGB, "DataDisk size must be positive and greater than 0"))
		}
		if utils.IsEmptyString(disk.StorageAccountType) {
			allErrs = append(allErrs, field.Required(fldPath.Child("storageAccountType"), "must provide storageAccountType"))
		}

		if disk.ImageRef != nil {
			allErrs = append(allErrs, validateStorageImageRef(*disk.ImageRef, fldPath.Child("imageRef"))...)
		}
	}

	for lun, numOccurrence := range luns {
		if numOccurrence > 1 {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("lun"), lun, fmt.Sprintf("DataDisk Lun '%d' duplicated %d times, Lun must be unique", lun, numOccurrence)))
		}
	}

	return allErrs
}

func validateIdentityID(identityID *string, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	if identityID != nil && !utils.IsEmptyString(*identityID) {
		if !isPrintableASCII(*identityID) {
			allErrs = append(allErrs, field.Invalid(fldPath, *identityID, "must contain only printable characters"))
		} else {
			resourceID, err := arm.ParseResourceID(*identityID)
			if err != nil {
				allErrs = append(allErrs, field.Invalid(fldPath, *identityID, fmt.Sprintf("must be a valid Azure resource ID: %v", err)))
			} else if resourceType := resourceID.ResourceType.Type; !strings.EqualFold(resourceType, "userAssignedIdentities") {
				allErrs = append(allErrs, field.Invalid(fldPath, *identityID, fmt.Sprintf("provided resource ID must be of type 'userAssignedIdentities', got '%s'", resourceType)))
			}
		}
	}
	return allErrs
}

func validateAvailabilityAndScalingConfig(properties api.AzureVirtualMachineProperties, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	isZoneConfigured := properties.Zone != nil
	isAvailabilitySetConfigured := properties.AvailabilitySet != nil && !utils.IsEmptyString(properties.AvailabilitySet.ID)
	if isAvailabilitySetConfigured {
		if !isPrintableASCII(properties.AvailabilitySet.ID) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("availabilitySet.id"), properties.AvailabilitySet.ID, "must contain only printable characters"))
		} else {
			resourceID, err := arm.ParseResourceID(properties.AvailabilitySet.ID)
			if err != nil {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("availabilitySet.id"), properties.AvailabilitySet.ID, fmt.Sprintf("must be a valid Azure resource ID: %v", err)))
			} else if resourceType := resourceID.ResourceType.Type; !strings.EqualFold(resourceType, "availabilitySets") {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("availabilitySet.id"), properties.AvailabilitySet.ID, fmt.Sprintf("provided resource ID must be of type 'availabilitySets', got '%s'", resourceType)))
			}
		}
	}
	isVirtualMachineScaleSetConfigured := properties.VirtualMachineScaleSet != nil && !utils.IsEmptyString(properties.VirtualMachineScaleSet.ID)
	if isVirtualMachineScaleSetConfigured {
		if !isPrintableASCII(properties.VirtualMachineScaleSet.ID) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("virtualMachineScaleSet.id"), properties.VirtualMachineScaleSet.ID, "must contain only printable characters"))
		} else {
			resourceID, err := arm.ParseResourceID(properties.VirtualMachineScaleSet.ID)
			if err != nil {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("virtualMachineScaleSet.id"), properties.VirtualMachineScaleSet.ID, fmt.Sprintf("must be a valid Azure resource ID: %v", err)))
			} else if resourceType := resourceID.ResourceType.Type; !strings.EqualFold(resourceType, "virtualMachineScaleSets") {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("virtualMachineScaleSet.id"), properties.VirtualMachineScaleSet.ID, fmt.Sprintf("provided resource ID must be of type 'virtualMachineScaleSets', got '%s'", resourceType)))
			}
		}
	}

	/*
			Azure API documentation clearly states that the consumers cannot set both VMSS and AvailabilitySet at the same time.
			However, there is no mention of Zones and how it relates to VMSS and AvailabilitySet. We have an additional
			constraint allowing only one of Zones, VMSS, AvailabilitySet to be set. Reasons:
			* By default VM lifecycle management is done by MCM and unless used it does not use VMSS or AvailabilitySet.
			* AvailabilitySet does not support multiple zones, therefore it does not make sense to have both set.
			* VMSS is configured by the consumer where different set of zones can be specified. Since we do not fetch VMSS configuration and validate that the zones
		      do not conflict with the Zones explicitly configured, we restrict it. Also, when using VMSS it only makes sense to allow zone settings as a configuration of VMSS.
			References:
				* https://learn.microsoft.com/en-us/azure/virtual-machine-scale-sets/virtual-machine-scale-sets-orchestration-modes?WT.mc_id=modinfra-11089-socuff#high-availability
				* https://github.com/Azure/azure-sdk-for-go/blob/b6d8699f156be94570b22ca755ffe850d1aa199b/sdk/resourcemanager/compute/armcompute/models.go#L6504-L6513
				* https://github.com/Azure/azure-sdk-for-go/blob/b6d8699f156be94570b22ca755ffe850d1aa199b/sdk/resourcemanager/compute/armcompute/models.go#L6592-L6597
	*/
	if !exactlyOneShouldBeTrue(isZoneConfigured, isAvailabilitySetConfigured, isVirtualMachineScaleSetConfigured) {
		allErrs = append(allErrs, field.Forbidden(fldPath.Child("zone|.availabilitySet|.virtualMachineScaleSet"), "Only one of Zone, AvailabilitySet and VirtualMachineScaleSet can be set."))
	}

	return allErrs
}

func validateCapacityReservationConfig(capacityReservationConfig *api.CapacityReservation, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if capacityReservationConfig == nil {
		return allErrs
	}

	if capacityReservationGroupID := capacityReservationConfig.CapacityReservationGroupID; capacityReservationGroupID != nil {
		if !isPrintableASCII(*capacityReservationGroupID) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("capacityReservationGroupID"), *capacityReservationGroupID, "must contain only printable characters"))
		} else {
			resourceID, err := arm.ParseResourceID(*capacityReservationGroupID)
			if err != nil {
				allErrs = append(
					allErrs,
					field.Invalid(
						fldPath.Child("capacityReservationGroupID"),
						*capacityReservationGroupID,
						fmt.Sprintf("invalid Azure resource ID: %v", err),
					),
				)
			} else if resourceType := resourceID.ResourceType.Type; !strings.EqualFold(resourceType, "CapacityReservationGroups") {
				allErrs = append(
					allErrs,
					field.Invalid(
						fldPath.Child("capacityReservationGroupID"),
						*capacityReservationGroupID,
						fmt.Sprintf("provided resource ID must be of type 'capacityReservationGroups', got '%s'", resourceType),
					),
				)
			}
		}
	}
	return allErrs
}

func validateTags(tags map[string]string, fldPath *field.Path) field.ErrorList {
	const (
		clusterKeyPrefix  = "kubernetes.io-cluster-"
		nodeRoleKeyPrefix = "kubernetes.io-role-"
	)
	var allErrs field.ErrorList
	if tags == nil {
		return append(allErrs, field.Required(fldPath.Child(clusterKeyPrefix, nodeRoleKeyPrefix), fmt.Sprintf("Tags starting with '%s' and '%s' must be set", clusterKeyPrefix, nodeRoleKeyPrefix)))
	}

	var clusterKeySet, nodeRoleKeySet bool
	for key, val := range tags {
		if !isPrintableASCII(key) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("key"), key, "tag key must contain only printable characters"))
		}
		if !isPrintableASCII(val) {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("value"), val, "tag value must contain only printable characters"))
		}
		if strings.HasPrefix(key, clusterKeyPrefix) {
			clusterKeySet = true
		} else if strings.HasPrefix(key, nodeRoleKeyPrefix) {
			nodeRoleKeySet = true
		}
	}
	if !clusterKeySet {
		allErrs = append(allErrs, field.Required(fldPath.Child(clusterKeyPrefix), fmt.Sprintf("Tag starting with %s must be set", clusterKeyPrefix)))
	}
	if !nodeRoleKeySet {
		allErrs = append(allErrs, field.Required(fldPath.Child(nodeRoleKeyPrefix), fmt.Sprintf("Tag starting with %s must be set", nodeRoleKeyPrefix)))
	}

	return allErrs
}

// validateURN validates if the URN format is as required by azure.
// URN has the following format: <Publisher>:<Offer>:<SKU>:<Version>
// The details of each part is as follows:
// Publisher: The organization that created the image. Examples: Canonical, MicrosoftWindowsServer
// Offer: The name of a group of related images created by a publisher. Examples: UbuntuServer, WindowsServer
// SKU: An instance of an offer, such as a major release of a distribution. Examples: 18.04-LTS, 2019-Datacenter
// Version: The version number of an image SKU.
func validateURN(urn string, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	urnParts := strings.Split(urn, ":")
	if len(urnParts) != 4 {
		return append(allErrs, field.Invalid(fldPath, urn, "invalid urn format, urn should be of the format publisher:offer:sku:version"))
	}
	urnPartLabels := []string{"publisher", "offer", "sku", "version"}
	for index, urnPart := range urnParts {
		if utils.IsEmptyString(urnPart) {
			allErrs = append(allErrs, field.Required(fldPath, fmt.Sprintf("urn must have %s", urnPartLabels[index])))
		} else if !isPrintableASCII(urnPart) {
			allErrs = append(allErrs, field.Invalid(fldPath, urnPart, fmt.Sprintf("urn %s must contain only printable characters", urnPartLabels[index])))
		}
	}

	return allErrs
}

func exactlyOneShouldBeTrue(conditions ...bool) bool {
	prevCondition := false
	for _, c := range conditions {
		if c && prevCondition {
			return false
		}
		prevCondition = c || prevCondition
	}
	return prevCondition
}

func stringTypesToString[T ~string](validValues []T) []string {
	res := make([]string, 0, len(validValues))
	for _, validValue := range validValues {
		res = append(res, string(validValue))
	}
	return res
}

func isValidEnumString(value string, validValues []string) bool {
	for _, validValue := range validValues {
		toStr := validValue
		if value == toStr {
			return true
		}
	}
	return false
}

// printableASCII matches strings that contain only printable characters (no control characters such as \n, \r, \x00).
var printableASCII = regexp.MustCompile(`^[[:print:]]*$`)

func isPrintableASCII(s string) bool {
	return printableASCII.MatchString(s)
}
